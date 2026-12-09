//go:build linux

package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestFileManagerLocationUsesNativeLinuxNames(t *testing.T) {
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	parent := filepath.Join(repo.Path, "shoot:2 ")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "frame.png")
	if err := os.WriteFile(path, []byte("registered fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("registered images = %v, err = %v", images, err)
	}
	id := images[0].ID
	if err := CheckAssetFileLocation(t.Context(), repo.Path, id, path); err != nil {
		t.Fatalf("native Linux path rejected: %v", err)
	}
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".moved", path); err != nil {
		t.Fatal(err)
	}
	if err := CheckAssetFileLocation(t.Context(), repo.Path, id, path); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("substituted link was accepted: %v", err)
	}
}
