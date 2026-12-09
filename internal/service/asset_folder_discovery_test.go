package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"loom/internal/store"
)

func TestDiscoverAssetFolderLoadsOnlyDirectMedia(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "album")
	if err := os.MkdirAll(filepath.Join(sub, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("folder fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(root, "outside.png")
	first := filepath.Join(sub, "a.png")
	last := filepath.Join(sub, "z.png")
	write(outside)
	write(first)
	write(filepath.Join(sub, "child", "nested.png"))
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	outer, err := repo.ListDirectory("")
	if err != nil || len(outer.Files) != 1 {
		t.Fatalf("out-of-folder fixture: %+v, %v", outer, err)
	}
	inner, err := repo.ListDirectory("album")
	if err != nil || len(inner.Files) != 1 {
		t.Fatalf("in-folder fixture: %+v, %v", inner, err)
	}
	aID := inner.Files[0].ID
	tag, err := repo.FindOrCreateTag("album tag")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AddImageTag(aID, tag); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("INSERT INTO relationships (source_image_id, derived_image_id, pairing_order) VALUES (?, ?, 1)", outer.Files[0].ID, aID); err != nil {
		t.Fatal(err)
	}
	write(last)

	var stats []string
	listing, err := discoverAssetFolder(context.Background(), root, "album", func(path string) error {
		stats = append(stats, filepath.Base(path))
		_, err := os.Stat(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if listing.RelPath != "album" || !slices.Equal(listing.Dirs, []string{"child"}) {
		t.Fatalf("folder: %q dirs=%v", listing.RelPath, listing.Dirs)
	}
	if !slices.Equal(stats, []string{"a.png", "z.png"}) {
		t.Fatalf("stat paths=%v, want just initial and newly discovered direct media", stats)
	}
	rows, deck := listing.Rows, listing.Deck
	if len(rows) != 2 || rows[0].FileName != "z.png" || rows[1].ID != aID {
		t.Fatalf("display rows not newest first: %+v", rows)
	}
	if !slices.Equal(deck, []int64{aID, rows[0].ID}) {
		t.Fatalf("deck not in filename order: %v", deck)
	}
	if !rows[1].Paired || !slices.Equal(rows[1].Tags, []string{"album tag"}) || rows[0].Paired {
		t.Fatalf("scoped tags or cross-folder pairing lost: %+v", rows)
	}
	if count, err := repo.ImageCount(); err != nil || count != 3 {
		t.Fatalf("catalog count=%d, error=%v; nested file must remain undiscovered", count, err)
	}
}

func TestDiscoverAssetFolderCancelsWhileWaitingForRepository(t *testing.T) {
	root := t.TempDir()
	release := store.LockRepoOperations(root)
	defer release()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := DiscoverAssetFolder(ctx, root, "")
		result <- err
	}()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("wait returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("folder waiting for repository lock did not stop")
	}
	if store.IsRepo(root) {
		t.Fatal("canceled discovery touched the catalog")
	}
}
