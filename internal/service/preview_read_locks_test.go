package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestPreviewReadLocksBusyAndRelease(t *testing.T) {
	repo := t.TempDir()
	key := fmt.Sprintf("%s\x00%d", repo, 42)
	tests := []struct {
		name string
		hold func() func()
	}{
		{"operation", func() func() { return store.LockRepoOperations(repo) }},
		{"image", func() func() { release, _ := acquirePreviewLock(context.Background(), key); return release }},
		{"rendition", func() func() { return lockRenditionRepository(repo) }},
		{"cache", func() func() { previewCacheFiles.Lock(); return previewCacheFiles.Unlock }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			release := tc.hold()
			if unlock, ok := tryPreviewReadLocks(context.Background(), repo, 42); ok {
				unlock()
				t.Fatal("acquired a held lock")
			}
			release()
			unlock, ok := tryPreviewReadLocks(context.Background(), repo, 42)
			if !ok {
				t.Fatal("partial acquisition leaked a lock")
			}
			unlock()
			previewLocks.Lock()
			entry := previewLocks.byKey[key]
			previewLocks.Unlock()
			if entry != nil {
				t.Fatal("image lease reference leaked")
			}
		})
	}
}

func TestPreviewReadLocksCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if unlock, ok := tryPreviewReadLocks(ctx, t.TempDir(), 1); ok {
		unlock()
		t.Fatal("acquired locks after cancellation")
	}
}

type cancelOnRecheck struct {
	context.Context
	checks int
}

func (c *cancelOnRecheck) Err() error {
	c.checks++
	if c.checks > 1 {
		return context.Canceled
	}
	return nil
}

func TestPreviewReadLocksCancelAfterAcquisition(t *testing.T) {
	repo := t.TempDir()
	ctx := &cancelOnRecheck{Context: context.Background()}
	if unlock, ok := tryPreviewReadLocks(ctx, repo, 1); ok {
		unlock()
		t.Fatal("acquired locks after cancellation")
	}
	unlock, ok := tryPreviewReadLocks(context.Background(), repo, 1)
	if !ok {
		t.Fatal("cancellation leaked locks")
	}
	unlock()
}

func TestPreviewReadLocksRegistryBusy(t *testing.T) {
	repo := t.TempDir()
	previewLocks.Lock()
	unlock, ok := tryPreviewReadLocks(context.Background(), repo, 1)
	previewLocks.Unlock()
	if ok {
		unlock()
		t.Fatal("acquired busy registry")
	}
	release, ok := store.TryLockRepoOperations(repo)
	if !ok {
		t.Fatal("operation lock leaked")
	}
	release()
}

func TestPreviewReadLocksExistingLease(t *testing.T) {
	repo := t.TempDir()
	key := fmt.Sprintf("%s\x00%d", repo, 1)
	lease, ok := acquireRenditionLease(context.Background(), key)
	if !ok {
		t.Fatal("could not acquire rendition lease")
	}
	if unlock, ok := tryPreviewReadLocks(context.Background(), repo, 1); ok {
		unlock()
		t.Fatal("bypassed rendition lease")
	}
	previewLocks.Lock()
	entry := previewLocks.byKey[key]
	if entry.renditionRefs != 1 || entry.adminRefs != 0 {
		t.Errorf("incorrect reference counts: rendition=%d admin=%d", entry.renditionRefs, entry.adminRefs)
	}
	previewLocks.Unlock()
	lease.Release()
	previewLocks.Lock()
	entry = previewLocks.byKey[key]
	previewLocks.Unlock()
	if entry != nil {
		t.Fatal("lease reference leaked")
	}
}

func TestPreviewReadLocksWithInvalidationAndClear(t *testing.T) {
	repoPath := t.TempDir()
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(repoPath, ".loom", "thumbs", "1-320-test.webp")
	for _, action := range []struct {
		name string
		run  func() error
	}{
		{"invalidation", func() error { _, err := (&ImageService{}).InvalidateRenditions(repoPath); return err }},
		{"clear", func() error {
			release, err := lockAndRemovePreviewCacheForImage(repoPath, 1)
			if err == nil {
				release()
			}
			return err
		}},
	} {
		t.Run(action.name, func(t *testing.T) {
			if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
				t.Fatal(err)
			}
			unlock, ok := tryPreviewReadLocks(context.Background(), repoPath, 1)
			if !ok {
				t.Fatal("could not acquire read locks")
			}
			started, done := make(chan struct{}), make(chan error, 1)
			go func() { close(started); done <- action.run() }()
			<-started
			unlock()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(cache); !os.IsNotExist(err) {
				t.Fatalf("cache was not cleared: %v", err)
			}
		})
	}
}
