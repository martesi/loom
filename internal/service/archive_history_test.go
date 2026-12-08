package service

import (
	"testing"

	"loom/internal/store"
)

func TestSetArchivedNoOpPreservesHistory(t *testing.T) {
	path := t.TempDir()
	id := seedImagesForOperationTest(t, path, 1)[0]
	images := &ImageService{}
	for range 2 {
		if err := images.SetArchived(path, id, true); err != nil {
			t.Fatal(err)
		}
	}
	history := &UndoService{}
	if undo, err := history.Undo(path); err != nil || undo == nil || !undo.Applied {
		t.Fatalf("undo archive = %+v, %v", undo, err)
	}
	if undo, err := history.Undo(path); err != nil || undo == nil || undo.Applied {
		t.Fatalf("no-op archive added a history entry: %+v, %v", undo, err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	row, err := repo.GetImageByID(id)
	if err != nil || row.Archived {
		t.Fatalf("one undo did not unarchive the asset: archive=%t, %v", row.Archived, err)
	}
}
