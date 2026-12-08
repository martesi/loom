package service

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"loom/internal/store"
)

var (
	ErrInvalidImageName       = errors.New("enter one valid media file name")
	ErrStaleImagePath         = errors.New("the selected file changed or is unavailable")
	ErrImageRenameUnconfirmed = errors.New("rename could not be confirmed")
)

// RenameImageFile keeps the selected media in its current folder, using the
// normal move history and collision policy. It verifies the Inspector source
// under the same repository lock as the move. An unconfirmed result can
// include a verified current path for reconciliation, not a successful rename.
func RenameImageFile(repoPath string, imageID int64, expectedPath, name string) (string, error) {
	name = strings.TrimSpace(name)
	if !filepath.IsLocal(name) || name == "." || name == ".." ||
		strings.ContainsAny(name, "/\\:*?\"<>|") || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		!store.IsMediaFile(name) {
		return "", ErrInvalidImageName
	}
	repo, unlock, err := openOperationRepo(repoPath)
	if err != nil {
		return "", err
	}
	defer unlock()
	defer repo.Close()
	image, err := repo.GetImageByID(imageID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrStaleImagePath
	}
	if err != nil {
		return "", err
	}
	if image.FilePath != expectedPath || image.Trashed || image.ImportUndone {
		return "", ErrStaleImagePath
	}
	source, err := os.Lstat(expectedPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrStaleImagePath
	}
	if err != nil {
		return "", err
	}
	sourceIdentity := store.FileIdentityAt(expectedPath, source)
	if source.Mode()&os.ModeSymlink != 0 {
		source, err = os.Stat(expectedPath)
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrStaleImagePath
		}
		if err != nil {
			return "", err
		}
	}
	if !source.Mode().IsRegular() {
		return "", ErrStaleImagePath
	}
	if name == filepath.Base(expectedPath) {
		return "", nil
	}
	// Do not follow a replaced parent directory out of the repository.
	dir, err := filepath.EvalSymlinks(filepath.Dir(expectedPath))
	if err != nil {
		return "", fmt.Errorf("resolve rename directory: %w", err)
	}
	rel, err := filepath.Rel(repo.Path, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrStaleImagePath
	}
	_, movedPath, err := moveFileAndRecord(repo.Path, repo, imageID, filepath.Join(rel, name))
	if err == nil {
		return movedPath, nil
	}
	// The history writer attempts the inverse on failure. Only reconcile
	// the catalog if the persisted row still names the same file on disk.
	current, readErr := repo.GetFilePath(imageID)
	if readErr == nil && (current == expectedPath || filepath.Dir(current) == dir) {
		observed, statErr := os.Lstat(current)
		if statErr == nil && sourceIdentity != "" && sourceIdentity == store.FileIdentityAt(current, observed) {
			if current == expectedPath {
				return "", err
			}
			return current, errors.Join(ErrImageRenameUnconfirmed, err)
		}
	}
	return "", errors.Join(ErrImageRenameUnconfirmed, err)
}
