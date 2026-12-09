package store

import (
	"context"
	"path/filepath"
	"sync"
)

// repoOperationLocks serializes undo-aware mutations within this process.
// Service RPCs intentionally open short-lived *sql.DB handles, so the lock
// belongs to the canonical repo path rather than to a Repo instance.
var repoOperationLocks sync.Map // map[string]chan struct{}

// LockRepoOperations acquires the process-local coordinator for repoPath.
// Callers must defer the returned unlock function immediately. The key is a
// canonical absolute path so relative paths and symlinked spellings of the
// same repository share one coordinator.
func LockRepoOperations(repoPath string) func() {
	gate := repoOperationGate(repoPath)
	gate <- struct{}{}
	return func() { <-gate }
}

// LockRepoOperationsContext waits for the same coordinator, but does not hold
// it if the caller is already canceled.
func LockRepoOperationsContext(ctx context.Context, repoPath string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	gate := repoOperationGate(repoPath)
	select {
	case gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-gate
			return nil, err
		}
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// TryLockRepoOperations attempts to acquire the same coordinator without waiting.
// Path canonicalization can still perform filesystem operations.
func TryLockRepoOperations(repoPath string) (func(), bool) {
	gate := repoOperationGate(repoPath)
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, true
	default:
		return nil, false
	}
}

func repoOperationGate(repoPath string) chan struct{} {
	key := canonicalRepoPath(repoPath)
	if value, ok := repoOperationLocks.Load(key); ok {
		return value.(chan struct{})
	}
	value, _ := repoOperationLocks.LoadOrStore(key, make(chan struct{}, 1))
	return value.(chan struct{})
}

func canonicalRepoPath(repoPath string) string {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return filepath.Clean(repoPath)
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return abs
}
