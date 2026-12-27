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
	_, err := assetFileEntries(ctx, repoPath, []LibraryRow{{ID: id, FilePath: path}}, false, false)
	return err
}

// ResolveAssetPathsForClipboard returns absolute targets in input order,
// without opening their contents.
func ResolveAssetPathsForClipboard(ctx context.Context, repoPath string, rows []LibraryRow) ([]string, error) {
	return assetFileEntries(ctx, repoPath, rows, true, false)
}

// ResolveRelativeAssetPathsForClipboard returns registered names relative to the
// canonical repository root, including the in-repository name of a linked asset.
func ResolveRelativeAssetPathsForClipboard(ctx context.Context, repoPath string, rows []LibraryRow) ([]string, error) {
	return assetFileEntries(ctx, repoPath, rows, true, true)
}

func assetFileEntries(ctx context.Context, repoPath string, rows []LibraryRow, pathOnly, relative bool) ([]string, error) {
	unlock, err := store.LockRepoOperationsContext(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	root, err := os.OpenRoot(repo.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return resolveAssetFileEntries(ctx, repo, root, rows, pathOnly, relative)
}

type assetPathProof struct {
	relative, resolved string
	entry, target      os.FileInfo
}

func resolveAssetFileEntries(ctx context.Context, repo *store.Repo, root *os.Root, rows []LibraryRow, pathOnly, relative bool) ([]string, error) {
	paths := make([]string, 0, len(rows))
	proofs := make([]assetPathProof, 0, len(rows))
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if row.Missing || row.Trashed {
			return nil, ErrStaleImagePath
		}
		proof, err := assetFileEntry(repo, root, row.ID, row.FilePath, pathOnly)
		if err != nil {
			return nil, err
		}
		name := proof.resolved
		if relative {
			name = proof.relative
		}
		paths = append(paths, name)
		proofs = append(proofs, proof)
	}
	// A row resolved first can change while a later filesystem lookup is
	// running. Recheck names and identities just before returning the batch.
	if pathOnly && len(proofs) > 1 {
		for i, proof := range proofs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := checkAssetPathProof(root, rows[i].FilePath, proof); err != nil {
				return nil, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return paths, nil
}

func checkAssetPathProof(root *os.Root, path string, proof assetPathProof) error {
	parent, err := openExportDirectory(root, filepath.Dir(proof.relative))
	if err != nil {
		return err
	}
	defer parent.Close()
	entry, err := parent.Lstat(filepath.Base(proof.relative))
	if err != nil || !os.SameFile(proof.entry, entry) {
		return ErrStaleImagePath
	}
	if proof.target == nil {
		return nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != proof.resolved {
		return ErrStaleImagePath
	}
	target, err := os.Stat(path)
	if err != nil || !os.SameFile(proof.target, target) {
		return ErrStaleImagePath
	}
	return nil
}

func assetFileEntry(repo *store.Repo, root *os.Root, id int64, path string, pathOnly bool) (assetPathProof, error) {
	current, err := repo.GetImageByID(id)
	if err != nil {
		return assetPathProof{}, err
	}
	relative, err := filepath.Rel(repo.Path, path)
	if current.FilePath != path || current.Trashed || current.ImportUndone || err != nil ||
		!filepath.IsLocal(relative) || exportPrivatePath(relative) || !store.IsMediaFile(relative) {
		return assetPathProof{}, ErrStaleImagePath
	}
	parent, err := openExportDirectory(root, filepath.Dir(relative))
	if err != nil {
		return assetPathProof{}, err
	}
	defer parent.Close()
	name := filepath.Base(relative)
	entry, err := parent.Lstat(name)
	if err != nil {
		return assetPathProof{}, ErrStaleImagePath
	}
	if pathOnly && entry.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return assetPathProof{}, fmt.Errorf("resolve clipboard link: %w", err)
		}
		target, err := os.Stat(resolved)
		if err != nil {
			return assetPathProof{}, err
		}
		liveEntry, entryErr := root.Lstat(relative)
		liveTarget, targetErr := os.Stat(path)
		if !target.Mode().IsRegular() || entryErr != nil || !os.SameFile(entry, liveEntry) ||
			targetErr != nil || !os.SameFile(target, liveTarget) {
			return assetPathProof{}, ErrStaleImagePath
		}
		return assetPathProof{relative, resolved, entry, target}, nil
	}
	if pathOnly && entry.Mode().IsRegular() {
		return assetPathProof{relative, path, entry, nil}, nil
	}
	if !entry.Mode().IsRegular() {
		return assetPathProof{}, ErrStaleImagePath
	}
	file, opened, err := openRegularNativeSource(parent, name)
	if err != nil {
		return assetPathProof{}, err
	}
	defer file.Close()
	if !os.SameFile(entry, opened) {
		return assetPathProof{}, ErrStaleImagePath
	}
	return assetPathProof{relative, path, entry, nil}, nil
}
