package service

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLocateAssetFolderRejectsStalePathWrongRepositoryAndTrash(t *testing.T) {
	path, repo, ids := graphFixture(t)
	image, err := repo.GetImageByID(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	api := &ImageService{}
	_, current, err := api.MoveFile(path, image.ID, filepath.Join("Nested", "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	location, err := LocateAssetFolder(t.Context(), path, image.ID, current)
	if err != nil {
		t.Fatal(err)
	}
	if location.Parent != "Nested" || len(location.Rows) != 1 || location.Rows[0].ID != image.ID {
		t.Fatalf("unexpected active catalog parent: %+v", location)
	}
	location.Mount.Close()
	otherPath, _, otherIDs := graphFixture(t)
	if otherIDs[0] != image.ID {
		t.Fatal("fixture needs overlapping IDs")
	}
	for _, tc := range []struct{ repo, expectedPath string }{
		{path, image.FilePath},
		{otherPath, current},
	} {
		if out, err := LocateAssetFolder(t.Context(), tc.repo, image.ID, tc.expectedPath); !errors.Is(err, ErrStaleImagePath) || out.Mount != nil {
			t.Fatalf("wrong target admitted: %+v, %v", out, err)
		}
	}
	if err := api.TrashImages(path, []int64{image.ID}); err != nil {
		t.Fatal(err)
	}
	trashed, err := repo.GetImageByID(image.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := LocateAssetFolder(t.Context(), path, image.ID, trashed.FilePath); !errors.Is(err, ErrStaleImagePath) || out.Mount != nil {
		t.Fatalf("Trash folder exposed as an active parent: %+v, %v", out, err)
	}
}
