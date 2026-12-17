package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"loom/internal/store"
)

// RevealInFileManager waits briefly for xdg-open to report launch failures.
// Some Linux handlers remain attached for the life of the file-manager window;
// do not block indefinitely or kill that window when the wait ends.
func RevealInFileManager(path string) error {
	var wait time.Duration
	if runtime.GOOS == "linux" {
		wait = 5 * time.Second
	}
	return startFileManager(path, wait)
}

func startFileManager(path string, wait time.Duration) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", "/select,", path)
	case "darwin":
		cmd = exec.Command("open", "-R", path)
	default:
		// xdg-open has no "select this file" concept on Linux — the
		// closest cross-desktop-environment behavior is opening the
		// containing folder.
		cmd = exec.Command("xdg-open", filepath.Dir(path))
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("reveal in file explorer: %w", err)
	}
	result := make(chan error, 1)
	go func() { result <- cmd.Wait() }()
	if wait == 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case err := <-result:
		if err != nil {
			return fmt.Errorf("file manager launcher: %w", err)
		}
	case <-timer.C:
		// Wait still reaps the handler whenever it exits.
	}
	return nil
}

// CheckAssetFileLocation verifies that an Inspector selection still refers to
// a regular, registered file inside the repository.
func CheckAssetFileLocation(ctx context.Context, repoPath string, id int64, path string) error {
	return checkAssetFileEntry(ctx, repoPath, id, path, false)
}

// CheckAssetPathForClipboard verifies the registered entry, not its target.
// Copying path text does not need access to the asset's contents.
func CheckAssetPathForClipboard(ctx context.Context, repoPath string, id int64, path string) error {
	return checkAssetFileEntry(ctx, repoPath, id, path, true)
}

func checkAssetFileEntry(ctx context.Context, repoPath string, id int64, path string, pathOnly bool) error {
	unlock, err := store.LockRepoOperationsContext(ctx, repoPath)
	if err != nil {
		return err
	}
	defer unlock()
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return err
	}
	defer repo.Close()
	current, err := repo.GetImageByID(id)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(repo.Path, path)
	if current.FilePath != path || current.Trashed || current.ImportUndone || err != nil ||
		!filepath.IsLocal(relative) || exportPrivatePath(relative) || !store.IsMediaFile(relative) {
		return ErrStaleImagePath
	}
	root, err := os.OpenRoot(repo.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	parent, err := openExportDirectory(root, filepath.Dir(relative))
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(relative)
	entry, err := parent.Lstat(name)
	if err != nil {
		return ErrStaleImagePath
	}
	if pathOnly {
		if entry.Mode().IsRegular() || entry.Mode()&os.ModeSymlink != 0 {
			return ctx.Err()
		}
		return ErrStaleImagePath
	}
	if !entry.Mode().IsRegular() {
		return ErrStaleImagePath
	}
	file, opened, err := openRegularNativeSource(parent, name)
	if err != nil {
		return err
	}
	defer file.Close()
	if !os.SameFile(entry, opened) {
		return ErrStaleImagePath
	}
	return ctx.Err()
}
