package service

import (
	"context"
	"fmt"

	"loom/internal/store"
)

// tryPreviewReadLocks takes only process-local locks. repoPath must be the
// canonical path from the opened repository, as used by rendition callers.
// It does not make filesystem or database operations nonblocking.
func tryPreviewReadLocks(ctx context.Context, repoPath string, imageID int64) (func(), bool) {
	unlockSource, ok := tryPreviewSourceLocks(ctx, repoPath, imageID)
	if !ok {
		return nil, false
	}
	if !previewCacheFiles.TryRLock() {
		unlockSource()
		return nil, false
	}
	unlock := func() {
		previewCacheFiles.RUnlock()
		unlockSource()
	}
	if ctx.Err() != nil {
		unlock()
		return nil, false
	}
	return unlock, true
}

func tryPreviewSourceLocks(ctx context.Context, repoPath string, imageID int64) (func(), bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	op, ok := store.TryLockRepoOperations(repoPath)
	if !ok {
		return nil, false
	}
	image, ok := tryPreviewImageLock(fmt.Sprintf("%s\x00%d", repoPath, imageID))
	if !ok {
		op()
		return nil, false
	}
	if !renditionRepositoryState.TryRLock() {
		image()
		op()
		return nil, false
	}
	unlock := func() {
		renditionRepositoryState.RUnlock()
		image()
		op()
	}
	if ctx.Err() != nil {
		unlock()
		return nil, false
	}
	return unlock, true
}

func tryPreviewImageLock(key string) (func(), bool) {
	if !previewLocks.TryLock() {
		return nil, false
	}
	entry := previewLocks.byKey[key]
	if entry == nil {
		entry = &previewLockEntry{lock: make(chan struct{}, 1)}
		previewLocks.byKey[key] = entry
	}
	select {
	case entry.lock <- struct{}{}:
		entry.adminRefs++
		previewLocks.Unlock()
		return func() {
			<-entry.lock
			releasePreviewLockRef(key, entry, true)
		}, true
	default:
		previewLocks.Unlock()
		return nil, false
	}
}
