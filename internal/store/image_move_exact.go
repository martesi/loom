package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrInvalidMovePath   = errors.New("enter a repository-relative media path in an existing folder")
	ErrMoveSourceChanged = errors.New("the selected file changed or is unavailable")
	ErrMoveCollision     = errors.New("the destination is already in use")
	ErrMoveUnconfirmed   = errors.New("the file move could not be confirmed")
)

// MovePath validates a portable relative media path without cleaning away traversal.
func MovePath(path string) (string, error) {
	path = strings.ReplaceAll(path, `\`, "/")
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if !validDirectoryName(part) || part == ".." || strings.TrimRight(part, " .") != part ||
			strings.ContainsAny(part, `<>:"|?*`) || strings.IndexFunc(part, func(r rune) bool { return r < ' ' }) >= 0 {
			return "", ErrInvalidMovePath
		}
	}
	if strings.EqualFold(parts[0], loomDirName) || !IsMediaFile(path) {
		return "", ErrInvalidMovePath
	}
	return filepath.FromSlash(path), nil
}

// MoveFileIdentity reads the identity from the selected catalog path for a later
// guarded move. A link or path outside the repository is not a move target.
func MoveFileIdentity(repoPath, path string) string {
	rel, ok := relUnder(repoPath, path)
	if !ok {
		return ""
	}
	root, err := os.OpenRoot(repoPath)
	if err != nil {
		return ""
	}
	defer root.Close()
	dir, name, err := openMoveParent(root, rel)
	if err != nil {
		return ""
	}
	defer dir.Close()
	return moveIdentity(dir, name)
}

func openMoveParent(root *os.Root, rel string) (*os.Root, string, error) {
	clean, err := MovePath(rel)
	if err != nil || clean != rel {
		return nil, "", ErrInvalidMovePath
	}
	parent := filepath.Dir(rel)
	if parent != "." {
		// Do not select a symlink or an alias as a destination folder.
		subpath := ""
		for _, part := range strings.Split(parent, string(filepath.Separator)) {
			subpath = filepath.Join(subpath, part)
			entry, err := root.Lstat(subpath)
			if err != nil || !entry.IsDir() {
				return nil, "", errors.Join(ErrInvalidMovePath, err)
			}
		}
	}
	dir, err := root.OpenRoot(parent)
	return dir, filepath.Base(rel), err
}

func moveIdentity(dir *os.Root, name string) string {
	entry, err := dir.Lstat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return ""
	}
	return RootFileIdentity(dir, name, entry)
}

// MoveImageExact changes a registered source to an exact, unoccupied path. The
// caller owns the repository operation lock for the mutation and history.
func (r *Repo) MoveImageExact(id int64, oldRel, newRel, identity string) error {
	if identity == "" {
		return ErrMoveSourceChanged
	}
	image, err := r.GetImageByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrMoveSourceChanged
	}
	if err != nil {
		return err
	}
	oldPath, newPath := filepath.Join(r.Path, oldRel), filepath.Join(r.Path, newRel)
	if image.FilePath != oldPath || image.Trashed || image.ImportUndone {
		return ErrMoveSourceChanged
	}
	root, err := os.OpenRoot(r.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	from, fromName, err := openMoveParent(root, oldRel)
	if err != nil {
		return errors.Join(ErrMoveSourceChanged, err)
	}
	defer from.Close()
	to, toName, err := openMoveParent(root, newRel)
	if err != nil {
		return errors.Join(ErrInvalidMovePath, err)
	}
	defer to.Close()
	if moveIdentity(from, fromName) != identity {
		return ErrMoveSourceChanged
	}
	if oldRel == newRel {
		return nil
	}
	var occupied bool
	if err := r.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM images WHERE file_path = ? AND id <> ?)`, newPath, id).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return ErrMoveCollision
	}
	if !sameMoveParent(root, oldRel, from) || !sameMoveParent(root, newRel, to) {
		return ErrMoveSourceChanged
	}

	if err := renameMoveEntry(from, fromName, to, toName, identity); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.Join(ErrMoveCollision, err)
		}
		return err
	}
	if moveIdentity(to, toName) != identity || !sameMoveParent(root, newRel, to) || !sameMoveParent(root, oldRel, from) {
		return errors.Join(ErrMoveUnconfirmed, rollbackMoveEntry(from, fromName, to, toName, identity))
	}

	result, err := r.DB.Exec(`UPDATE images SET file_path = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND file_path = ? AND trashed = 0 AND import_undone = 0`, newPath, id, oldPath)
	if err == nil {
		var rows int64
		rows, err = result.RowsAffected()
		if err == nil && rows != 1 {
			err = ErrMoveSourceChanged
		}
	}
	if err != nil {
		if undoErr := rollbackMoveEntry(from, fromName, to, toName, identity); undoErr != nil {
			return errors.Join(ErrMoveUnconfirmed, err, undoErr)
		}
		return err
	}
	return nil
}

func sameMoveParent(root *os.Root, path string, want *os.Root) bool {
	current, _, err := openMoveParent(root, path)
	if err != nil {
		return false
	}
	defer current.Close()
	got, err := current.Stat(".")
	pinned, pinErr := want.Stat(".")
	return err == nil && pinErr == nil && os.SameFile(got, pinned)
}

func rollbackMoveEntry(from *os.Root, fromName string, to *os.Root, toName, identity string) error {
	if err := renameMoveEntry(to, toName, from, fromName, identity); err != nil {
		return fmt.Errorf("restore original file location: %w", err)
	}
	return nil
}
