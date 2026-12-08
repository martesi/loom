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
	expectedInfo, expectedErr := os.Stat(expected)
	actualInfo, actualErr := os.Stat(actual)
	sameFile := "not checked"
	if expectedErr == nil && actualErr == nil {
		sameFile = fmt.Sprintf("%t", os.SameFile(expectedInfo, actualInfo))
	}
	return fmt.Sprintf("expected path %s (statErr=%v); actual path %s (statErr=%v); sameFile=%s",
		cameraPathDetail(expected), expectedErr, cameraPathDetail(actual), actualErr, sameFile)
}

func cameraTestPathsSameFile(expected, actual string) bool {
	expectedInfo, expectedErr := os.Stat(expected)
	actualInfo, actualErr := os.Stat(actual)
	return expectedErr == nil && actualErr == nil && os.SameFile(expectedInfo, actualInfo)
}

func cameraPathDetail(path string) string {
	absolute, absoluteErr := filepath.Abs(path)
	resolved, resolvedErr := filepath.EvalSymlinks(path)
	return fmt.Sprintf("value=%q bytes=[% x] clean=%q volume=%q abs=%q(absErr=%v) eval=%q(evalErr=%v)",
		path, []byte(path), filepath.Clean(path), filepath.VolumeName(path), absolute, absoluteErr, resolved, resolvedErr)
}

func cameraWorkspacePath(workspace *WorkspaceData) string {
	if workspace == nil {
		return "<nil>"
	}
	return workspace.Repository.Path
}
