package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestInspectorMoveRejectsDestinationAliasAtConfirmation(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	move, err := PrepareInspectorMove(t.Context(), root, id, source, identity, "Album/moved.png")
	if err != nil {
		t.Fatal(err)
	}
	defer move.Close()
	album := filepath.Join(root, "Album")
	if err := os.Rename(album, filepath.Join(root, "original-album")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, album); err != nil {
		t.Fatal(err)
	}
	if _, err := move.Apply(); !errors.Is(err, store.ErrInvalidMovePath) {
		t.Fatalf("confirm move to a substituted folder: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "moved.png")); !os.IsNotExist(err) {
		t.Fatalf("aliased move wrote outside the repository: %v", err)
	}
	if path, err := repo.GetFilePath(id); err != nil || path != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("aliased move changed original identity or catalog path: %q %v", path, err)
	}
	if cursor, err := repo.UndoCursor(); err != nil || cursor != 0 {
		t.Fatalf("rejected confirmation advanced history: %d, %v", cursor, err)
	}
}
