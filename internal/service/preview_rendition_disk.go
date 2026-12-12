package service

import (
	"context"
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Invalidation fences cache writes that were still encoding when the clear
// began. The same epoch also excludes older in-memory fallback images.
var nativePreviewCacheEpochs = struct {
	sync.Mutex
	byRepository map[string]uint64
}{byRepository: make(map[string]uint64)}

func nativePreviewCacheEpoch(repoPath string) uint64 {
	nativePreviewCacheEpochs.Lock()
	defer nativePreviewCacheEpochs.Unlock()
	return nativePreviewCacheEpochs.byRepository[repoPath]
}

func advanceNativePreviewCacheEpoch(repoPath string) {
	nativePreviewCacheEpochs.Lock()
	nativePreviewCacheEpochs.byRepository[repoPath]++
	nativePreviewCacheEpochs.Unlock()
}

// persistNativeRendition publishes already validated WebP bytes under the
// Wails cache key. The caller holds the repository and image locks after
// checking the latest source. Cache failure does not hide a valid preview.
func (p *previewSession) persistNativeRendition(ctx context.Context, r PreviewRequest, token, encodedPath string) {
	if !previewCacheFiles.TryLock() {
		return
	}
	defer previewCacheFiles.Unlock()
	name, err := previewCacheName(r.ImageID, r.Tier, token)
	if err != nil {
		return
	}
	rootIdentity, err := purgeDirectoryIdentity(p.root.root)
	if err != nil {
		return
	}
	cache, err := openPurgeRepositoryPath(p.repo.Path, filepath.Join(p.repo.Path, filepath.Dir(name)), rootIdentity)
	if err != nil {
		return
	}
	defer cache.Close()
	name = filepath.Base(name)
	if _, err := cache.Lstat(name); !os.IsNotExist(err) {
		return
	}

	source, err := os.Open(encodedPath)
	if err != nil {
		return
	}
	defer source.Close()
	tmp := ".preview-" + rand.Text() + ".tmp"
	file, err := cache.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	defer cache.Remove(tmp)
	n, copyErr := io.Copy(file, io.LimitReader(renditionSourceReader{ctx, source}, maxConfinedPreviewBytes+1))
	if closeErr := file.Close(); copyErr != nil || closeErr != nil || n <= 0 || n > maxConfinedPreviewBytes || ctx.Err() != nil {
		return
	}
	if err := cache.Rename(tmp, name); err != nil {
		return
	}
	// Reuse the shared retention policy, but avoid scanning the entire
	// directory once per image while a dense Canvas is opening.
	if p.writtenPreviews%256 == 0 {
		prunePreviewEntries(cache.FS(), cache.Remove, time.Now())
	}
	p.writtenPreviews++
}
