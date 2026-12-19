package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// SystemPreviewCachePath is the generated preview namespace for the current
// repository directory. A different repository at the same path gets a
// different namespace, even if it reuses asset IDs and source revisions.
func SystemPreviewCachePath(repoPath string) (string, error) {
	canonical, err := filepath.EvalSymlinks(repoPath)
	if err != nil {
		return "", err
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return "", err
	}
	defer root.Close()
	identity, err := purgeDirectoryIdentity(root)
	if err != nil {
		return "", err
	}
	base, relative, err := systemPreviewCacheLocation(canonical, identity)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, relative), nil
}

func systemPreviewCacheLocation(repoPath, identity string) (base, relative string, err error) {
	base, err = os.UserCacheDir()
	if err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(base) || identity == "" {
		return "", "", errInvalidPreviewFile
	}
	key := sha256.Sum256([]byte(repoPath + "\x00" + identity))
	return base, filepath.Join("loom", "renditions", fmt.Sprintf("%x", key)), nil
}

func openSystemPreviewCache(repoPath, identity, folder string, create bool) (*os.Root, error) {
	base, relative, err := systemPreviewCacheLocation(repoPath, identity)
	if err != nil {
		return nil, err
	}
	// The OS-selected user cache itself is trusted. Its Loom-owned children
	// must be plain directories and are opened through that pinned root.
	if create {
		if err := os.MkdirAll(base, 0o700); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return openPlainDirectory(root, filepath.Join(relative, folder), create)
}

var errSystemPreviewCacheUnavailable = errors.New("system preview cache directory unavailable")

func openSnapshotCacheFile(root *confinedPreview, name string, system bool) (*os.File, error) {
	if !system {
		return openPreviewFile(root, name)
	}
	identity, err := purgeDirectoryIdentity(root.root)
	if err != nil {
		return nil, err
	}
	cache, err := openSystemPreviewCache(root.path, identity, "thumbs", false)
	if err != nil {
		return nil, errors.Join(errSystemPreviewCacheUnavailable, err)
	}
	defer cache.Close()
	return openRenditionSource(&confinedPreview{root: cache}, filepath.Base(name))
}

func openPreferredSnapshotCacheFile(root *confinedPreview, name string) (*os.File, bool, error) {
	file, err := openSnapshotCacheFile(root, name, true)
	if err == nil || (!errors.Is(err, os.ErrNotExist) && !errors.Is(err, errSystemPreviewCacheUnavailable)) {
		return file, true, err
	}
	// Existing repositories can use their old previews without rewriting
	// the catalog. New renders are published only to the system cache.
	file, err = openSnapshotCacheFile(root, name, false)
	return file, false, err
}

// Called under the same file lock as publication, with a verified repository
// identity. A zero image ID clears every generated file in this namespace.
func removeSystemPreviewCache(ctx context.Context, repoPath, identity string, id int64) (int, error) {
	disk, err := openNativePreviewDisk(repoPath, identity, false)
	if err != nil {
		return 0, err
	}
	defer disk.close()
	entries, _, err := disk.entries(ctx)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		if id != 0 && !isPurgePreviewName(entry.name, id) {
			continue
		}
		if err := disk.remove(entry); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return removed, err
		}
		removed++
	}
	return removed, nil
}
