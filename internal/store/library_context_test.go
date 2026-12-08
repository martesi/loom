package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestLibraryContextQueriesCloseRowsWhenCanceledDuringScan(t *testing.T) {
	for _, stage := range []string{"images", "tags", "relationships"} {
		t.Run(stage, func(t *testing.T) {
			repo, imageIDs := libraryContextFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			canceledAfterScan := func() { cancel() }

			switch stage {
			case "images":
				rows, err := repo.listImagesFilteredContext(ctx, LibraryQuery{Status: "all"}, canceledAfterScan)
				if !errors.Is(err, context.Canceled) || rows != nil {
					t.Fatalf("canceled image scan = %v, %v; want no partial rows", rows, err)
				}
			case "tags":
				rows, err := repo.tagsForImagesContext(ctx, imageIDs, canceledAfterScan)
				if !errors.Is(err, context.Canceled) || rows != nil {
					t.Fatalf("canceled tag scan = %v, %v; want no partial rows", rows, err)
				}
			case "relationships":
				rows, err := repo.listStoredRelationshipsContext(ctx, canceledAfterScan)
				if !errors.Is(err, context.Canceled) || rows != nil {
					t.Fatalf("canceled relationship scan = %v, %v; want no partial rows", rows, err)
				}
			}

			queryCtx, queryCancel := context.WithTimeout(context.Background(), time.Second)
			defer queryCancel()
			var one int
			if err := repo.DB.QueryRowContext(queryCtx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
				t.Fatalf("SQLite connection remained busy after canceled %s scan: value=%d err=%v", stage, one, err)
			}
		})
	}
}

func libraryContextFixture(t *testing.T) (*Repo, []int64) {
	t.Helper()
	repo, err := Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Errorf("close fixture repo: %v", err)
		}
	})
	var imageIDs []int64
	for i := 0; i < 2; i++ {
		result, err := repo.DB.Exec(`INSERT INTO images(file_path) VALUES (?)`, filepath.Join(repo.Path, fmt.Sprintf("%d.png", i)))
		if err != nil {
			t.Fatal(err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		imageIDs = append(imageIDs, id)
	}
	tagID, err := repo.FindOrCreateTag("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddImageTag(imageIDs[0], tagID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, imageIDs[0], imageIDs[1]); err != nil {
		t.Fatal(err)
	}
	return repo, imageIDs
}
