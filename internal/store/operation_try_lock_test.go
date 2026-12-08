package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTryLockRepoOperationsCanonical(t *testing.T) {
	repo := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(repo, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	release := LockRepoOperations(repo)
	if unlock, ok := TryLockRepoOperations(alias); ok {
		unlock()
		t.Fatal("alias bypassed operation lock")
	}
	release()
	unlock, ok := TryLockRepoOperations(alias)
	if !ok {
		t.Fatal("failed to acquire released lock")
	}
	unlock()
}
