package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestCanvasEmptyHistoryKeepsUnrelatedRepositoryState(t *testing.T) {
	desktop, dispatch, tester, fixture := openCanvasPointerFixture(t)
	assertUnrelatedState := seedUnrelatedCanvasEditState(t, fixture.path)

	// The fixture's expired Trash row is unrelated to this history session.
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.DB.Exec("DELETE FROM operation_log")
	closeErr := repo.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("clear fixture history: %v; close: %v", err, closeErr)
	}
	for _, tc := range []struct {
		mods    ui.Modifiers
		message string
	}{
		{ui.Cmd, "Nothing to undo."},
		{ui.Cmd | ui.Shift, "Nothing to redo."},
	} {
		tester.Key(tc.mods, ui.KeyZ)
		awaitCanvasEdit(t, desktop, dispatch, tester, tc.message)
		assertUnrelatedState()
	}
}

func seedUnrelatedCanvasEditState(t *testing.T, path string) func() {
	t.Helper()
	trashPath, trashID, err := seedExpiredTrash(path)
	if err != nil {
		t.Fatal(err)
	}
	discoveryPath := filepath.Join(path, "not-yet-registered.png")
	writePNG(t, discoveryPath, color.RGBA{B: 200, A: 255})
	return func() {
		t.Helper()
		if _, err := os.Stat(trashPath); err != nil {
			t.Fatalf("Canvas edit removed unrelated Trash bytes: %v", err)
		}
		repo, err := store.OpenReadOnly(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		defer repo.Close()
		var count int
		if err := repo.DB.QueryRow("SELECT COUNT(*) FROM images WHERE id = ? AND trashed = 1", trashID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("Canvas edit changed unrelated Trash row: count=%d err=%v", count, err)
		}
		if err := repo.DB.QueryRow("SELECT COUNT(*) FROM images WHERE file_path = ?", discoveryPath).Scan(&count); err != nil || count != 0 {
			t.Fatalf("Canvas edit discovered unrelated image: count=%d err=%v", count, err)
		}
	}
}
