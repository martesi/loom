package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestRenameImageFileRejectsStaleSource(t *testing.T) {
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := repo.Path
	actual := filepath.Join(root, "already-moved.png")
	if err := os.WriteFile(actual, []byte("same asset"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = repo.DB.Exec("INSERT INTO images(id, file_path) VALUES (1, ?)", actual)
	if closeErr := repo.Close(); err != nil || closeErr != nil {
		t.Fatal(errors.Join(err, closeErr))
	}

	path, err := RenameImageFile(root, 1, filepath.Join(root, "previous.png"), "unexpected.png")
	if path != "" || !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("stale rename = %q, %v", path, err)
	}
	data, err := os.ReadFile(actual)
	if err != nil || string(data) != "same asset" {
		t.Fatalf("stale rename changed the current file: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "unexpected.png")); !os.IsNotExist(err) {
		t.Fatalf("stale rename created a file: %v", err)
	}
}
