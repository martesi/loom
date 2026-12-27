package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"loom/internal/store"
)

func purgeableFileType(info os.FileInfo) bool {
	return info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode()&os.ModeSymlink != 0
}

func matchesRootedPurgeFile(root string, parent *os.Root, name string, info os.FileInfo, identity, digest string) bool {
	if !purgeableFileType(info) || identity == "" || store.RootFileIdentity(parent, name, info) != identity {
		return false
	}
	if digest != "" && !matchesRootedPurgeDigest(root, parent, name, info, digest) {
		return false
	}
	current, err := parent.Lstat(name)
	return err == nil && purgeableFileType(current) && current.Mode().Type() == info.Mode().Type() &&
		os.SameFile(info, current) && info.Size() == current.Size() && info.ModTime().Equal(current.ModTime())
}

func matchesRootedPurgeDigest(root string, parent *os.Root, name string, info os.FileInfo, digest string) bool {
	if path, linked := strings.CutPrefix(digest, store.ImportHardlinkProofPrefix); linked {
		if !pathInside(filepath.Join(root, ".loom", "import-anchors"), path) || !info.Mode().IsRegular() {
			return false
		}
		anchor, basename, err := openPurgeParent(root, path)
		if err != nil {
			return false
		}
		defer anchor.Close()
		original, err := anchor.Lstat(basename)
		return err == nil && original.Mode().IsRegular() && os.SameFile(info, original)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := parent.Readlink(name)
		return err == nil && digest == fmt.Sprintf("symlink:%x", sha256.Sum256([]byte(target)))
	}
	file, opened, err := openRegularNativeSource(parent, name)
	if err != nil {
		return false
	}
	defer file.Close()
	if !os.SameFile(info, opened) {
		return false
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	return err == nil && fmt.Sprintf("%x", hash.Sum(nil)) == digest
}

// removeConfirmedPurgePreviews never treats a repository path as a pattern.
// It uses the same writer locks as the preview cache and removes only regular
// files in the opened, confined directory.
func removeConfirmedPurgePreviews(repo *store.Repo, imageID int64, rootIdentity, cacheIdentity string) error {
	release, ok := acquirePreviewLock(context.Background(), fmt.Sprintf("%s\x00%d", repo.Path, imageID))
	if !ok {
		return fmt.Errorf("preview lock unavailable")
	}
	defer release()
	previewCacheFiles.Lock()
	defer previewCacheFiles.Unlock()
	if _, err := removeSystemPreviewCache(context.Background(), repo.Path, rootIdentity, imageID); err != nil {
		return err
	}
	cachePath := filepath.Join(repo.Path, ".loom", "thumbs")
	cache, err := openPurgeRepositoryPath(repo.Path, cachePath, rootIdentity)
	if err != nil {
		return err
	}
	defer cache.Close()
	openedIdentity, err := purgeDirectoryIdentity(cache)
	if err != nil || openedIdentity != cacheIdentity {
		return errors.Join(fmt.Errorf("preview cache directory changed; leave previews untouched"), err)
	}
	tx, err := repo.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE images SET id = id WHERE 0"); err != nil {
		return err
	}
	entries, err := fs.ReadDir(cache.FS(), ".")
	if err != nil {
		return err
	}
	var claims *purgeClaims
	for _, entry := range entries {
		name := entry.Name()
		if !isPurgePreviewName(name, imageID) {
			continue
		}
		current, err := cache.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !current.Mode().IsRegular() {
			return fmt.Errorf("preview entry %q is not a regular file", name)
		}
		identity := store.RootFileIdentity(cache, name, current)
		if identity == "" {
			return fmt.Errorf("cannot verify preview %q", name)
		}
		if claims == nil {
			claims, err = currentPurgeClaims(tx)
			if err != nil {
				return err
			}
		}
		if err := claims.reject(filepath.Join(cachePath, name), identity); err != nil {
			return err
		}
		if !matchesRootedPurgeFile(repo.Path, cache, name, current, identity, "") {
			return fmt.Errorf("preview %q changed; leave it untouched", name)
		}
		if err := cache.Remove(name); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func isPurgePreviewName(name string, id int64) bool {
	suffix, ok := strings.CutPrefix(name, fmt.Sprintf("%d-", id))
	if !ok {
		return false
	}
	tier, revision, ok := strings.Cut(suffix, "-")
	if !ok {
		return false
	}
	switch tier {
	case "320", "640", "1280", "2048":
	default:
		return false
	}
	revision, ok = strings.CutSuffix(revision, ".webp")
	if !ok || len(revision) != 16 || strings.ToLower(revision) != revision {
		return false
	}
	_, err := hex.DecodeString(revision)
	return err == nil
}
