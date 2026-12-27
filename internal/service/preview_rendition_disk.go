package service

import (
	"context"
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"sync"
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

// persistNativeRendition publishes complete WebP bytes under the
// system cache key. The caller holds the repository and image locks after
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
	disk, err := openNativePreviewDisk(p.repo.Path, rootIdentity, true)
	if err != nil {
		return
	}
	defer disk.close()
	cache := disk.dirs[0]
	if cache == nil {
		return
	}
	name = filepath.Base(name)
	if _, err := cache.Lstat(name); !os.IsNotExist(err) {
		return
	}

	source, err := os.Open(encodedPath)
	if err != nil {
		return
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxConfinedPreviewBytes {
		return
	}
	pending := nativePreviewDiskFile{name: name, tier: r.Tier, bytes: info.Size()}
	bytes, admit, err := disk.reserve(ctx, NativePreviewDiskBudgetBytes(), pending, false)
	if err != nil || !admit {
		return
	}
	// A temp and its final name are the same inode. Reserve its total
	// contribution before opening it; only the final name is accounted.
	tmp := ".preview-" + rand.Text() + ".tmp"
	file, err := cache.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return
	}
	defer cache.Remove(tmp)
	n, copyErr := io.Copy(file, io.LimitReader(renditionSourceReader{ctx, source}, pending.bytes+1))
	if closeErr := file.Close(); copyErr != nil || closeErr != nil || n != pending.bytes || ctx.Err() != nil {
		return
	}
	if err := cache.Rename(tmp, name); err != nil {
		return
	}
	disk.remember(bytes + n)
}
