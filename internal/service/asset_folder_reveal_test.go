package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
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

func TestLocateAssetFolderDoesNotRecoverUnrelatedPublication(t *testing.T) {
	path, repo, ids := graphFixture(t)
	_, current, err := (&ImageService{}).MoveFile(path, ids[0], filepath.Join("Nested", "selected.png"))
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := repo.UndoCursor()
	if err != nil || cursor == 0 {
		t.Fatalf("expected existing move history: %d, %v", cursor, err)
	}
	const batch = "unrelated-interrupted-publish"
	anchor := filepath.Join(repo.Path, ".loom", "import-anchors", batch, "0")
	target := filepath.Join(repo.Path, "Nested", "partially-published.png")
	if err := os.MkdirAll(filepath.Dir(anchor), 0o700); err != nil {
		t.Fatal(err)
	}
	const bytes = "unrelated interrupted publication"
	if err := os.WriteFile(anchor, []byte(bytes), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(anchor)
	if err != nil {
		t.Fatal(err)
	}
	identity := store.FileIdentityAt(anchor, info)
	digest, err := importEntryDigest(anchor, info)
	if err != nil {
		t.Fatal(err)
	}
	if err := createImportIntent(repo, batch, []ClipboardMedia{{Name: "partially-published.png"}}, []string{target}, []string{anchor}, []string{digest}); err != nil {
		t.Fatal(err)
	}
	if err := markImportStageComplete(repo, batch, 0, identity, digest); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(anchor, target); err != nil {
		t.Fatal(err)
	}

	location, err := LocateAssetFolder(t.Context(), path, ids[0], current)
	if err != nil {
		t.Fatal(err)
	}
	defer location.Mount.Close()
	if len(location.Rows) != 1 || location.Rows[0].ID != ids[0] {
		t.Fatalf("unrelated publication appeared in the mounted catalog: %+v", location.Rows)
	}
	var intents, history int
	err = repo.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM import_batch_intents WHERE batch_id = ?),
		(SELECT COUNT(*) FROM operation_log)`, batch).Scan(&intents, &history)
	if err != nil || intents != 1 || history != 1 {
		t.Fatalf("reveal changed durable intent or history: %d/%d, %v", intents, history, err)
	}
	if got, err := repo.UndoCursor(); err != nil || got != cursor {
		t.Fatalf("reveal changed the undo cursor: %d, %v; want %d", got, err, cursor)
	}
	expectImportBytes(t, anchor, bytes)
	expectImportBytes(t, target, bytes)

	// Prove the deliberately interrupted publication was recoverable.
	if err := recoverImportIntents(repo); err != nil {
		t.Fatal(err)
	}
	expectAbsentImport(t, anchor)
	expectAbsentImport(t, target)
}
