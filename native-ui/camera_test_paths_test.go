package nativeui

import (
	"testing"

	"loom/internal/store"
)

// canonicalCameraTestPath uses the same store bootstrap path resolution as
// production repository opens. Keep filesystem identity assertions portable
// across platforms that resolve temporary-directory aliases differently.
func canonicalCameraTestPath(t *testing.T, path string) string {
	t.Helper()
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatalf("canonicalize camera test repository %q: %v", path, err)
	}
	canonical := repo.Path
	if err := repo.Close(); err != nil {
		t.Fatalf("close camera test repository %q: %v", canonical, err)
	}
	return canonical
}
