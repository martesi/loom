package store

import (
	"path/filepath"
	"sync"
)

// repoOperationLocks serializes undo-aware mutations within this process.
// Service RPCs intentionally open short-lived *sql.DB handles, so the lock
// belongs to the canonical repo path rather than to a Repo instance.
var repoOperationLocks sync.Map // map[string]*sync.Mutex

// LockRepoOperations acquires the process-local coordinator for repoPath.
// Callers must defer the returned unlock function immediately. The key is a
// canonical absolute path so relative paths and symlinked spellings of the
// same repository share one coordinator.
func LockRepoOperations(repoPath string) func() {
	mu := repoOperationMutex(repoPath)
	mu.Lock()
	return mu.Unlock
}

// TryLockRepoOperations attempts to acquire the same coordinator without waiting.
// Path canonicalization can still perform filesystem operations.
func TryLockRepoOperations(repoPath string) (func(), bool) {
	mu := repoOperationMutex(repoPath)
	if !mu.TryLock() {
		return nil, false
	}
	return mu.Unlock, true
}

func repoOperationMutex(repoPath string) *sync.Mutex {
	key := canonicalRepoPath(repoPath)
	value, _ := repoOperationLocks.LoadOrStore(key, &sync.Mutex{})
	return value.(*sync.Mutex)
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
