package service

import (
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLinuxInspectorRenameCaseOnlyKeepsExactSpellingAndHistory(t *testing.T) {
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	source := filepath.Join(repo.Path, "asset.png")
	target := filepath.Join(repo.Path, "Asset.png")
	if err := os.WriteFile(source, []byte("same media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("INSERT INTO images(id, file_path) VALUES (1, ?)", source); err != nil {
		t.Fatal(err)
	}
	identity := store.MoveFileIdentity(repo.Path, source)
	if identity == "" {
		t.Fatal("missing original file identity")
	}
	assertPath := func(want string) {
		t.Helper()
		path, err := repo.GetFilePath(1)
		if err != nil || path != want || store.MoveFileIdentity(repo.Path, want) != identity {
			t.Fatalf("catalog path or file identity changed: %q, %v; want %q", path, err, want)
		}
		files, err := filepath.Glob(filepath.Join(repo.Path, "*.png"))
		if err != nil || len(files) != 1 || files[0] != want {
			t.Fatalf("media paths = %v, %v; want only %q", files, err, want)
		}
	}
	if path, err := RenameImageFile(repo.Path, 1, source, filepath.Base(target)); err != nil || path != target {
		t.Fatalf("case-only rename = %q, %v; want %q", path, err, target)
	}
	assertPath(target)
	undo := &UndoService{}
	mustUndo(t, undo, repo.Path, false)
	assertPath(source)
	mustUndo(t, undo, repo.Path, true)
	assertPath(target)
}
