package service

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"loom/internal/store"
)

type AssetFolderLocation struct {
	Parent string
	Dirs   []string
	Rows   []LibraryRow
	Mount  *os.Root // Caller owns this handle on success.
}

// LocateAssetFolder reads the mounted physical parent of one confirmed catalog
// asset without registering media, refreshing the workspace, or purging trash.
func LocateAssetFolder(ctx context.Context, repoPath string, id int64, expectedPath string) (AssetFolderLocation, error) {
	var out AssetFolderLocation
	if err := ctx.Err(); err != nil {
		return out, err
	}
	unlock := store.LockRepoOperations(repoPath)
	defer unlock()
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return out, err
	}
	defer repo.Close()

	current, err := repo.GetImageByID(id)
	if err != nil {
		return out, err
	}
	relative, err := filepath.Rel(repo.Path, current.FilePath)
	if err != nil || !filepath.IsLocal(relative) || current.FilePath != expectedPath ||
		current.Trashed || current.ImportUndone || !store.IsMediaFile(relative) {
		return out, ErrStaleImagePath
	}
	first, _, _ := strings.Cut(relative, string(filepath.Separator))
	if first == ".loom" || runtime.GOOS == "windows" && strings.EqualFold(first, ".loom") {
		return out, ErrStaleImagePath
	}
	parent, name := filepath.Split(relative)
	parent = filepath.Clean(parent)
	if parent == "." {
		parent = ""
	}
	mount, err := store.OpenMountedDirectory(repo.Path, parent)
	if err != nil {
		return out, err
	}
	defer func() {
		if out.Mount == nil {
			_ = mount.Close()
		}
	}()
	entry, err := mount.Stat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return out, ErrStaleImagePath
	}
	file, info, err := openRegularNativeSource(mount, name)
	if err != nil {
		return out, err
	}
	defer file.Close()
	if !os.SameFile(entry, info) {
		return out, ErrStaleImagePath
	}

	dirs, images, err := repo.ListRegisteredDirectory(ctx, parent, mount)
	if err != nil {
		return out, err
	}
	rows, err := libraryRowsForImages(ctx, repoPath, repo, images, nil, func(path string) error {
		entry, err := mount.Stat(filepath.Base(path))
		if err == nil && !entry.Mode().IsRegular() {
			return ErrStaleImagePath
		}
		return err
	})
	if err != nil {
		return out, err
	}
	rows = slices.DeleteFunc(rows, func(row LibraryRow) bool { return row.Missing })
	i := slices.IndexFunc(rows, func(row LibraryRow) bool {
		return row.ID == id && row.FilePath == expectedPath
	})
	live, err := repo.GetImageByID(id)
	if err != nil {
		return out, err
	}
	if i < 0 || live.Trashed || live.ImportUndone || live.FilePath != expectedPath {
		return out, ErrStaleImagePath
	}
	resolved, err := store.OpenMountedDirectory(repo.Path, parent)
	if err != nil {
		return out, ErrStaleImagePath
	}
	defer resolved.Close()
	originalParent, originalErr := mount.Stat(".")
	liveParent, parentErr := resolved.Stat(".")
	entry, entryErr := resolved.Stat(name)
	if originalErr != nil || parentErr != nil || !os.SameFile(originalParent, liveParent) ||
		entryErr != nil || !os.SameFile(info, entry) {
		return out, ErrStaleImagePath
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	out = AssetFolderLocation{Parent: parent, Dirs: dirs, Rows: rows, Mount: mount}
	return out, nil
}
