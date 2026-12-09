package store

import (
	"errors"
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
