package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func bootstrapCameraTestRepo(t *testing.T, path string) *store.Repo {
	t.Helper()
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatalf("bootstrap camera test repository %q: %v", path, err)
	}
	return repo
}

func cameraTestPathDetails(expected, actual string) string {
	return fmt.Sprintf("Bootstrap.Path %s; repoapp.Open path %s; same-file=%v",
		cameraPathDetail(expected), cameraPathDetail(actual), cameraPathsSameFile(expected, actual))
}

func cameraPathDetail(path string) string {
	absolute, absoluteErr := filepath.Abs(path)
	resolved, resolvedErr := filepath.EvalSymlinks(path)
	return fmt.Sprintf("value=%q bytes=[% x] clean=%q volume=%q abs=%q(absErr=%v) eval=%q(evalErr=%v)",
		path, []byte(path), filepath.Clean(path), filepath.VolumeName(path), absolute, absoluteErr, resolved, resolvedErr)
}

func cameraPathsSameFile(first, second string) bool {
	firstInfo, firstErr := os.Stat(first)
	secondInfo, secondErr := os.Stat(second)
	return firstErr == nil && secondErr == nil && os.SameFile(firstInfo, secondInfo)
}

func cameraWorkspacePath(workspace *WorkspaceData) string {
	if workspace == nil {
		return "<nil>"
	}
	return workspace.Repository.Path
}
