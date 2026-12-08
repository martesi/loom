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
	trashed := filepath.Join(root, "trashed.png")
	_, err = repo.DB.Exec("INSERT INTO images(id, file_path) VALUES (1, ?)", actual)
	_, trashErr := repo.DB.Exec("INSERT INTO images(id, file_path, trashed) VALUES (2, ?, 1)", trashed)
	if err := errors.Join(err, trashErr, repo.Close()); err != nil {
		t.Fatal(err)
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
	if err := os.WriteFile(trashed, []byte("not available to rename"), 0o600); err != nil {
		t.Fatal(err)
	}
	if path, err := RenameImageFile(root, 2, trashed, "unexpected.png"); path != "" || !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("trashed rename = %q, %v", path, err)
	}
}

func TestRenameImageFileReconcilesOnlyVerifiedPathAfterFailedInverse(t *testing.T) {
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	root := repo.Path
	old := filepath.Join(root, "original.png")
	want := filepath.Join(root, "moved.png")
	if err := os.WriteFile(old, []byte("same asset"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`
		INSERT INTO images(id, file_path) VALUES (1, ?);
		CREATE TRIGGER reject_move_log BEFORE INSERT ON operation_log
			BEGIN SELECT RAISE(ABORT, 'forced history failure'); END;
		CREATE TRIGGER reject_move_inverse BEFORE UPDATE OF file_path ON images
			WHEN substr(NEW.file_path, -12) = 'original.png'
			BEGIN SELECT RAISE(ABORT, 'forced inverse failure'); END;`, old); err != nil {
		t.Fatal(err)
	}
	path, err := RenameImageFile(root, 1, old, "moved.png")
	if path != want || !errors.Is(err, ErrImageRenameUnconfirmed) {
		t.Fatalf("uncertain rename = %q, %v; want verified current path and unconfirmed status", path, err)
	}
	if persisted, err := repo.GetFilePath(1); err != nil || persisted != want {
		t.Fatalf("verified path does not match SQLite: %q, %v", persisted, err)
	}
	if bytes, err := os.ReadFile(want); err != nil || string(bytes) != "same asset" {
		t.Fatalf("verified destination has wrong content: %q, %v", bytes, err)
	}
}
