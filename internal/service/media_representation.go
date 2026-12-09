package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/store"
)

// Stash directories must be real project directories, never links from a
// repository to another location.
func prepareReplacementDirectory(repoPath, relative string) error {
	root, err := os.OpenRoot(repoPath)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := ""
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		opened, err := openExportDirectory(root, dir)
		if err != nil {
			return err
		}
		if err := opened.Close(); err != nil {
			return err
		}
	}
	return nil
}

func verifyRepresentationDirectories(repoPath, active, stashDir string) error {
	root, err := os.OpenRoot(repoPath)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, path := range []string{filepath.Dir(active), stashDir} {
		relative, err := filepath.Rel(repoPath, path)
		if err != nil || !filepath.IsLocal(relative) {
			return ErrStaleImagePath
		}
		opened, err := openExportDirectory(root, relative)
		if err != nil {
			return err
		}
		if err := opened.Close(); err != nil {
			return err
		}
	}
	return nil
}

func swapRepresentation(repo *store.Repo, step representationStepPayload) error {
	image, err := repo.GetImageByID(step.ImageID)
	if err != nil {
		return err
	}
	stash := filepath.Dir(step.IncomingPath)
	if image.Trashed || image.ImportUndone || stash != filepath.Dir(step.OutgoingStash) ||
		filepath.Dir(image.FilePath) != filepath.Dir(step.ActivePath) {
		return ErrStaleImagePath
	}
	if err := verifyRepresentationDirectories(repo.Path, image.FilePath, stash); err != nil {
		return err
	}
	err = repo.SwapRepresentation(step.ImageID, step.OutgoingStash, step.IncomingPath, step.ActivePath, step.OutgoingHash, step.IncomingHash)
	if errors.Is(err, store.ErrMoveSourceChanged) {
		return errors.Join(ErrStaleImagePath, err)
	}
	return err
}
