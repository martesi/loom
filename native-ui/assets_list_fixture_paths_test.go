package nativeui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAssetsCancellationFixturesUseCanonicalRepositoryPaths(t *testing.T) {
	assetPath := disposableAssetRepository(t, "single-asset repo")
	cancellationPath, _ := disposableCancellationRepository(t, "cancellation repo")
	assertRepositoryPathSameFile(t, assetPath, mustResolveRepositoryPath(t, assetPath))
	assertRepositoryPathSameFile(t, cancellationPath, mustResolveRepositoryPath(t, cancellationPath))
}

func mustResolveRepositoryPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve repository path %q: %v", path, err)
	}
	return resolved
}

func assertRepositoryPathSameFile(t *testing.T, expected, actual string) {
	t.Helper()
	expectedInfo, err := os.Stat(expected)
	if err != nil {
		t.Fatalf("stat expected repository path %q: %v", expected, err)
	}
	actualInfo, err := os.Stat(actual)
	if err != nil {
		t.Fatalf("stat actual repository path %q: %v", actual, err)
	}
	// SameFile also covers Windows long/short path spellings, so the assertion
	// checks filesystem identity rather than depending on path-string form.
	if !os.SameFile(expectedInfo, actualInfo) {
		t.Fatalf("repository paths identify different directories: expected=%q actual=%q", expected, actual)
	}
}
