package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestWindowsInspectorRenameCaseOnlyKeepsExactSpellingAndHistory(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	want := filepath.Join(root, "Source.png")
	assertAt := func(path string) {
		t.Helper()
		if got, err := repo.GetFilePath(id); err != nil || got != path || store.MoveFileIdentity(root, got) != identity {
			t.Fatalf("catalog path or file identity changed: %q, %v; want %q", got, err, path)
		}
		files, err := filepath.Glob(filepath.Join(root, "*.png"))
		if err != nil || len(files) != 1 || files[0] != path {
			t.Fatalf("on-disk spelling = %v, %v; want only %q", files, err, path)
		}
	}
	if got, err := RenameImageFile(root, id, source, filepath.Base(want)); err != nil || got != want {
		t.Fatalf("case-only Rename = %q, %v; want %q", got, err, want)
	}
	assertAt(want)
	undo := &UndoService{}
	mustUndo(t, undo, root, false)
	assertAt(source)
	mustUndo(t, undo, root, true)
	assertAt(want)
}

func TestWindowsInspectorRenameCaseOnlyRejectsCatalogConflict(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	want := filepath.Join(root, "Source.png")
	if _, err := repo.DB.Exec("INSERT INTO images(file_path) VALUES (?)", want); err != nil {
		t.Fatal(err)
	}
	before, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := RenameImageFile(root, id, source, filepath.Base(want)); got != "" || !errors.Is(err, store.ErrMoveCollision) {
		t.Fatalf("conflicting Rename = %q, %v; want collision", got, err)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("conflicting rename changed source path or identity: %q, %v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == filepath.Base(want) {
			t.Fatalf("conflicting rename changed the on-disk spelling: %q", entry.Name())
		}
	}
	if got, err := repo.UndoCursor(); err != nil || got != before {
		t.Fatalf("conflicting rename changed history: %d, %v; want %d", got, err, before)
	}
}
