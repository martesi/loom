//go:build !linux && !windows

package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublicPreviewUnsupported(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".loom"), 0755); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(dir)
	if session != nil || !errors.Is(err, errConfinedPreviewUnsupported) {
		t.Fatalf("unsupported: %v", err)
	}
}
