//go:build windows || linux

package service

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"loom/internal/store"
)

func moveFixture(t *testing.T) (root string, repo *store.Repo, id int64, source, identity string) {
	t.Helper()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	root = repo.Path
	source = filepath.Join(root, "source.png")
	if err := os.WriteFile(source, []byte("move fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := repo.DB.QueryRow(`SELECT id FROM images WHERE file_path = ?`, source).Scan(&id); err != nil {
		t.Fatal(err)
	}
	identity = store.MoveFileIdentity(root, source)
	if identity == "" {
		t.Fatal("missing fixture identity")
	}
	if err := os.Mkdir(filepath.Join(root, "Album"), 0o700); err != nil {
		t.Fatal(err)
	}
	return
}

func moveInspectorFixture(t *testing.T, root string, id int64, source, identity, dest string) (string, error) {
	t.Helper()
	move, err := PrepareInspectorMove(t.Context(), root, id, source, identity, dest)
	if err != nil {
		return "", err
	}
	defer move.Close()
	return move.Apply()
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
	if got, err := moveInspectorFixture(t, root, id, source, identity, "Album/moved.png"); err != nil || got != dest {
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
		if got, err := moveInspectorFixture(t, root, id, source, identity, path); got != "" || !errors.Is(err, store.ErrInvalidMovePath) {
			t.Errorf("unsafe move %q returned %q, %v", path, got, err)
		}
	}
	if got, err := moveInspectorFixture(t, root, id, source, identity, "Album/moved.png"); got != "" || !errors.Is(err, store.ErrMoveCollision) {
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
	if got, err := moveInspectorFixture(t, root, id, source, identity, "Album/free.png"); got != "" || !errors.Is(err, store.ErrMoveSourceChanged) {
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
	if got, err := moveInspectorFixture(t, root, id, source, identity, "Album/moved.png"); got != "" || err == nil || errors.Is(err, store.ErrMoveUnconfirmed) {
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
	if base != "source.png" {
		t.Fatalf("unexpected fixture name %q", base)
	}
	lower := filepath.Join(root, "case.png")
	if got, err := moveInspectorFixture(t, root, id, source, identity, "case.png"); err != nil || got != lower {
		t.Fatalf("prepare lower-case source = %q, %v", got, err)
	}
	want := filepath.Join(root, "Case.png")
	if got, err := moveInspectorFixture(t, root, id, lower, identity, "Case.png"); err != nil || got != want {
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
	if got, err := moveInspectorFixture(t, root, id, source, identity, "Alias/moved.png"); got != "" || !errors.Is(err, store.ErrInvalidMovePath) {
		t.Fatalf("aliased move = %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "moved.png")); !os.IsNotExist(err) {
		t.Fatalf("aliased move wrote outside the repository: %v", err)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("aliased move changed original identity or catalog path: %q %v", got, err)
	}
}

func TestInspectorMoveCursorFailureLeavesFileAndCatalogUnchanged(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	dest, err := moveInspectorFixture(t, root, id, source, identity, "Album/moved.png")
	if err != nil {
		t.Fatal(err)
	}
	cursorBefore, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`CREATE TRIGGER refuse_cursor BEFORE UPDATE ON settings
		WHEN OLD.key = 'undo_cursor' BEGIN SELECT RAISE(ABORT, 'forced cursor failure'); END`); err != nil {
		t.Fatal(err)
	}
	result, err := (&UndoService{}).Undo(root)
	if err != nil || result == nil || result.Applied || !strings.Contains(result.Error, "forced cursor failure") {
		t.Fatalf("failed history replay = %+v, %v", result, err)
	}
	if cursor, err := repo.UndoCursor(); err != nil || cursor != cursorBefore {
		t.Fatalf("failed replay changed cursor to %d, want %d: %v", cursor, cursorBefore, err)
	}
	if path, err := repo.GetFilePath(id); err != nil || path != dest || store.MoveFileIdentity(root, dest) != identity {
		t.Fatalf("failed replay changed catalog or entry: %q, %v", path, err)
	}
	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Fatalf("failed replay recreated source path: %v", err)
	}
}

func TestInspectorMoveRejectsCaseFoldedCatalogClaim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows folds catalog paths")
	}
	root, repo, id, source, identity := moveFixture(t)
	key := filepath.Join(root, "Album", "MiSsInG.png")
	if _, err := repo.DB.Exec(`INSERT INTO images (file_path) VALUES (?)`, key); err != nil {
		t.Fatal(err)
	}
	if path, err := moveInspectorFixture(t, root, id, source, identity, "Album/missing.png"); path != "" || !errors.Is(err, store.ErrMoveCollision) {
		t.Fatalf("case-folded catalog reservation = %q, %v", path, err)
	}
	if path, err := repo.GetFilePath(id); err != nil || path != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("rejected move changed source: %q, %v", path, err)
	}
}

func TestInspectorMovePrepareKeepsFileAndHistoryUntouchedBeforeConfirmation(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	move, err := PrepareInspectorMove(t.Context(), root, id, source, identity, "Album/moved.png")
	if err != nil {
		t.Fatal(err)
	}
	move.Close()
	if path, err := repo.GetFilePath(id); err != nil || path != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("preparation changed source: %q, %v", path, err)
	}
	if cursor, err := repo.UndoCursor(); err != nil || cursor != 0 {
		t.Fatalf("preparation advanced history: %d, %v", cursor, err)
	}
}

func TestInspectorMoveCommitFailureCompensatesPhysicalRename(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	if _, err := repo.DB.Exec(`CREATE TABLE test_move_parent (id INTEGER PRIMARY KEY);
		CREATE TABLE test_move_commit_guard (
			parent_id INTEGER REFERENCES test_move_parent(id) DEFERRABLE INITIALLY DEFERRED
		);
		CREATE TRIGGER refuse_move_commit AFTER UPDATE OF file_path ON images
			BEGIN INSERT INTO test_move_commit_guard(parent_id) VALUES (1); END`); err != nil {
		t.Fatal(err)
	}
	path, err := moveInspectorFixture(t, root, id, source, identity, "Album/moved.png")
	if path != "" || err == nil || errors.Is(err, store.ErrMoveUnconfirmed) ||
		!strings.Contains(err.Error(), "commit guarded move") {
		t.Fatalf("move with deferred commit failure = %q, %v", path, err)
	}
	if got, err := repo.GetFilePath(id); err != nil || got != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("commit failure lost original identity or catalog path: %q, %v", got, err)
	}
	if cursor, err := repo.UndoCursor(); err != nil || cursor != 0 {
		t.Fatalf("failed commit advanced history: %d, %v", cursor, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "Album", "moved.png")); !os.IsNotExist(err) {
		t.Fatalf("commit compensation left a destination: %v", err)
	}
}
