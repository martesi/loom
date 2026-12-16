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

func TestArchiveRejectsAssetsNoLongerEligible(t *testing.T) {
	for _, column := range []string{"trashed", "import_undone"} {
		t.Run(column, func(t *testing.T) {
			path, repo, ids := graphFixture(t)
			if _, err := repo.DB.Exec("UPDATE images SET "+column+"=1 WHERE id=?", ids[0]); err != nil {
				t.Fatal(err)
			}
			before, err := repo.UndoCursor()
			if err != nil {
				t.Fatal(err)
			}
			api := &ImageService{}
			for _, archive := range []bool{true, false} {
				if err := api.SetArchived(path, ids[0], archive); err == nil {
					t.Errorf("archive=%v reported success for %s asset", archive, column)
				}
			}
			row, err := repo.GetImageByID(ids[0])
			if err != nil || row.Archived {
				t.Fatalf("failed operation changed asset archive state: %+v, %v", row, err)
			}
			if after, err := repo.UndoCursor(); err != nil || after != before {
				t.Fatalf("failed operation changed history: %d→%d, %v", before, after, err)
			}
		})
	}
}
