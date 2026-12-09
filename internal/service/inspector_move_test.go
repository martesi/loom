package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"loom/internal/store"
)

func moveFixture(t *testing.T) (root string, repo *store.Repo, id int64, source, identity string) {
	t.Helper()
	root, repo, ids := graphFixture(t)
	id = ids[0]
	image, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	source = image.FilePath
	identity = store.MoveFileIdentity(root, source)
	if identity == "" {
		t.Fatal("missing fixture identity")
	}
	if err := os.Mkdir(filepath.Join(root, "Album"), 0o700); err != nil {
		t.Fatal(err)
	}
	return
}

func TestInspectorMoveExactPathAndUndo(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	dest := filepath.Join(root, "Album", "moved.png")
	assertAt := func(path, absent string) {
		t.Helper()
		if got, err := repo.GetFilePath(id); err != nil || got != path || store.MoveFileIdentity(root, path) != identity {
			t.Fatalf("original identity missing from catalog and disk at %q: path=%q err=%v", path, got, err)
		}
		if _, err := os.Lstat(absent); !os.IsNotExist(err) {
			t.Fatalf("previous path %q still exists: %v", absent, err)
		}
	}
	cursorBefore, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := MoveInspectorFile(root, id, source, identity, "Album/moved.png"); err != nil || got != dest {
		t.Fatalf("move returned %q, %v; want %q", got, err, dest)
	}
	assertAt(dest, source)
	if err := os.WriteFile(source, []byte("external collision"), 0o600); err != nil {
		t.Fatal(err)
	}
	undo := &UndoService{}
	if outcome, err := undo.Undo(root); err != nil || outcome == nil || outcome.Applied || !strings.Contains(outcome.Error, store.ErrMoveCollision.Error()) {
		t.Fatalf("undo accepted an occupied exact target: %+v, %v", outcome, err)
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != "external collision" {
		t.Fatalf("undo changed the collision: %q %v", got, err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	mustUndo(t, undo, root, false)
	assertAt(source, dest)
	if cursor, err := repo.UndoCursor(); err != nil || cursor != cursorBefore {
		t.Fatalf("undo cursor up to %d, want %d: %v", cursor, cursorBefore, err)
	}
	mustUndo(t, undo, root, true)
	assertAt(dest, source)
}

func TestInspectorMoveRejectsUnsafePathsCollisionsAndSamePathReplacement(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	dest := filepath.Join(root, "Album", "moved.png")
	if err := os.WriteFile(dest, []byte("existing destination"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		"../escape.png", "Album/../a.png", "/absolute.png", `C:\elsewhere.png`, ".loom/private.png",
		"Album/folder/unknown.png", "Album/not-media.txt",
	}
	for _, path := range paths {
		if got, err := MoveInspectorFile(root, id, source, identity, path); got != "" || !errors.Is(err, store.ErrInvalidMovePath) {
			t.Errorf("unsafe move %q returned %q, %v", path, got, err)
		}
	}
	if got, err := MoveInspectorFile(root, id, source, identity, "Album/moved.png"); got != "" || !errors.Is(err, store.ErrMoveCollision) {
		t.Fatalf("occupied move = %q, %v", got, err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "existing destination" {
		t.Fatalf("destination changed: %q, %v", got, err)
	}
	if err := os.Rename(source, filepath.Join(root, "held-original.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("different entry"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := MoveInspectorFile(root, id, source, identity, "Album/free.png"); got != "" || !errors.Is(err, store.ErrMoveSourceChanged) {
		t.Fatalf("replacement source move = %q, %v", got, err)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != source {
		t.Fatalf("rejected move changed catalog: %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "Album", "free.png")); !os.IsNotExist(err) {
		t.Fatalf("rejected move created a target: %v", err)
	}
}

func TestInspectorMoveHistoryFailureRestoresOriginalIdentity(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	if _, err := repo.DB.Exec(`CREATE TRIGGER deny_move_history BEFORE INSERT ON operation_log
		BEGIN SELECT RAISE(ABORT, 'forced history failure'); END`); err != nil {
		t.Fatal(err)
	}
	if got, err := MoveInspectorFile(root, id, source, identity, "Album/moved.png"); got != "" || err == nil || errors.Is(err, store.ErrMoveUnconfirmed) {
		t.Fatalf("failed move and verified rollback = %q, %v", got, err)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("rollback lost original identity or catalog path: %q %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "Album", "moved.png")); !os.IsNotExist(err) {
		t.Fatalf("rollback left a destination file: %v", err)
	}
}

func TestInspectorMoveCaseOnlyKeepsSpellingAndIdentity(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	base := filepath.Base(source)
	if base != "0.png" {
		t.Fatalf("unexpected fixture name %q", base)
	}
	lower := filepath.Join(root, "case.png")
	if got, err := MoveInspectorFile(root, id, source, identity, "case.png"); err != nil || got != lower {
		t.Fatalf("prepare lower-case source = %q, %v", got, err)
	}
	want := filepath.Join(root, "Case.png")
	if got, err := MoveInspectorFile(root, id, lower, identity, "Case.png"); err != nil || got != want {
		t.Fatalf("case-only move = %q, %v; want %q", got, err, want)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != want || store.MoveFileIdentity(root, got) != identity {
		t.Fatalf("case-only move changed identity or catalog path: %q, %v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == "case.png" {
			t.Fatal("directory still has the original spelling")
		}
		if entry.Name() == "Case.png" {
			return
		}
	}
	t.Fatal("directory is missing the requested spelling")
}

func TestInspectorMoveDoesNotFollowDestinationFolderAlias(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "Alias")); err != nil {
		t.Skipf("creating a directory symlink is unavailable: %v", err)
	}
	if got, err := MoveInspectorFile(root, id, source, identity, "Alias/moved.png"); got != "" || !errors.Is(err, store.ErrInvalidMovePath) {
		t.Fatalf("aliased move = %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "moved.png")); !os.IsNotExist(err) {
		t.Fatalf("aliased move wrote outside the repository: %v", err)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("aliased move changed original identity or catalog path: %q %v", got, err)
	}
}
