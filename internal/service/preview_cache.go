package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const previewEncoderVersion = "webp-v1"

var stillRenditionDeadline = 5 * time.Second
var videoRenditionDeadline = 30 * time.Second
var previewSlots = make(chan struct{}, 2)
var previewLocks = struct {
	sync.Mutex
	byKey map[string]*previewLockEntry
}{byKey: make(map[string]*previewLockEntry)}
var previewCacheFiles sync.RWMutex

type previewLockEntry struct {
	lock chan struct{}
	refs int
}

func previewRevision(path string, size int64, modTime time.Time, sourceRevision ...int64) string {
	var persisted int64
	if len(sourceRevision) > 0 {
		persisted = sourceRevision[0]
	}
	revision := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s", path, size, modTime.UnixNano(), persisted, previewEncoderVersion)))
	return hex.EncodeToString(revision[:8])
}

// lockAndRemovePreviewCacheForImage keeps all tiers locked until the caller
// deletes the database row, so no preview work can publish a new cache entry after
// purge has removed the old ones.
func lockAndRemovePreviewCacheForImage(repoPath string, imageID int64) (func(), error) {
	var releases []func()
	key := fmt.Sprintf("%s\x00%d", repoPath, imageID)
	release, ok := acquirePreviewLock(context.Background(), key)
	if !ok {
		return nil, fmt.Errorf("preview lock unavailable")
	}
	releases = append(releases, release)
	previewCacheFiles.Lock()
	matches, err := filepath.Glob(filepath.Join(repoPath, ".loom", "thumbs", fmt.Sprintf("%d-*.webp", imageID)))
	if err == nil {
		for _, match := range matches {
			if removeErr := os.Remove(match); removeErr != nil && !os.IsNotExist(removeErr) {
				err = removeErr
				break
			}
		}
	}
	previewCacheFiles.Unlock()
	if err != nil {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
		return nil, err
	}
	return func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}, nil
}

func prunePreviewEntries(dir fs.FS, remove func(string) error, now time.Time) {
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return
	}
	type cachedFile struct {
		path    string
		modTime time.Time
	}
	files := make([]cachedFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".webp" {
			continue
		}
		path := entry.Name()
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if now.Sub(info.ModTime()) > 30*24*time.Hour {
			_ = remove(path)
			continue
		}
		files = append(files, cachedFile{path: path, modTime: info.ModTime()})
	}
	if len(files) <= 5000 {
		return
	}
	candidates := files[:0]
	for _, file := range files {
		if now.Sub(file.modTime) > time.Hour {
			candidates = append(candidates, file)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].modTime.Before(candidates[j].modTime) })
	removeCount := len(files) - 4500
	if removeCount > len(candidates) {
		removeCount = len(candidates)
	}
	for _, file := range candidates[:removeCount] {
		_ = remove(file.path)
	}
}

func acquirePreviewSlot(ctx context.Context) (func(), int) {
	select {
	case previewSlots <- struct{}{}:
		return func() { <-previewSlots }, 0
	case <-ctx.Done():
		return nil, -1
	}
}

func acquirePreviewLock(ctx context.Context, key string) (func(), bool) {
	previewLocks.Lock()
	entry := previewLocks.byKey[key]
	if entry == nil {
		entry = &previewLockEntry{lock: make(chan struct{}, 1)}
		previewLocks.byKey[key] = entry
	}
	entry.refs++
	previewLocks.Unlock()
	select {
	case entry.lock <- struct{}{}:
		return func() {
			<-entry.lock
			releasePreviewLockRef(key, entry)
		}, true
	case <-ctx.Done():
		releasePreviewLockRef(key, entry)
		return nil, false
	}
}

func releasePreviewLockRef(key string, entry *previewLockEntry) {
	previewLocks.Lock()
	entry.refs--
	if entry.refs == 0 && len(entry.lock) == 0 {
		delete(previewLocks.byKey, key)
	}
	previewLocks.Unlock()
}
