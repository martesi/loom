package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"loom/internal/store"
)

type previewSource struct {
	path     string
	size     int64
	modTime  time.Time
	revision int64
}

func renditionCachePath(dir string, id int64, tier int, source previewSource) string {
	return filepath.Join(dir, fmt.Sprintf("%d-%d-%s.webp", id, tier, previewRevision(source.path, source.size, source.modTime, source.revision)))
}

func previewTestAsset(t *testing.T) (string, int64, string) {
	t.Helper()
	repoPath := t.TempDir()
	asset := filepath.Join(repoPath, "asset.png")
	if err := os.WriteFile(asset, []byte("original source bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("registered images = %d, err = %v", len(images), err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET width = 2400, height = 1600 WHERE id = ?`, images[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repoPath, images[0].ID, asset
}

func TestPreviewURLChangesWithSourceRevision(t *testing.T) {
	repoPath, id, source := previewTestAsset(t)
	first := previewURL(repoPath, id, source)
	old, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("replacement source by"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(source, old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = repo.Close()
	clearRenditionMetadata(repoPath)
	second := previewURL(repoPath, id, source)
	if first == second || !strings.Contains(first, "?v=") || !strings.Contains(second, "?v=") {
		t.Fatalf("preview URLs did not track source revision: %q, %q", first, second)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	oldCache := renditionCachePath(filepath.Join(repoPath, ".loom", "thumbs"), id, 640, previewSource{path: source, size: info.Size(), modTime: info.ModTime(), revision: 1})
	newCache := renditionCachePath(filepath.Join(repoPath, ".loom", "thumbs"), id, 640, previewSource{path: source, size: info.Size(), modTime: info.ModTime(), revision: 2})
	if oldCache == newCache {
		t.Fatalf("rendition cache key did not change with source revision: %q", oldCache)
	}
}

func TestCanvasRegistrationEstablishesMissingUpgradeFingerprint(t *testing.T) {
	repoPath, id, _ := previewTestAsset(t)
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec(`UPDATE images SET source_fingerprint = NULL, file_size = NULL, content_hash = NULL, width = 100, height = 100 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	_ = repo.Close()
	// The upgraded row has the same stat marker but no fingerprint, as it does
	// immediately after migration 0006. Normal canvas registration establishes it.
	if _, err := (&ImageService{}).LoadCanvas(repoPath); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	row, err := reopened.GetImageByID(id)
	if err != nil || row.SourceFingerprint == "" {
		t.Fatalf("Canvas registration did not establish source fingerprint: %v", err)
	}
}

func TestExplorerRegistrationEstablishesSourceFingerprint(t *testing.T) {
	repoPath := t.TempDir()
	source := filepath.Join(repoPath, "explorer.png")
	if err := os.WriteFile(source, []byte("explorer source bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	listing, err := repo.ListDirectory("")
	if err != nil {
		t.Fatal(err)
	}
	if len(listing.Files) != 1 || listing.Files[0].SourceFingerprint == "" {
		t.Fatalf("Explorer registration lacks a fingerprint: %+v", listing.Files)
	}
	_ = repo.Close()
}

func TestPurgeRemovesEveryPreviewTier(t *testing.T) {
	repoPath, id, _ := previewTestAsset(t)
	cacheDir := filepath.Join(repoPath, ".loom", "thumbs")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tier := range []int{320, 640, 1280, 2048} {
		name := fmt.Sprintf("%d-%d-revision.webp", id, tier)
		if err := os.WriteFile(filepath.Join(cacheDir, name), []byte("preview"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&ImageService{}).PurgeImages(repoPath, []int64{id}); err != nil {
		t.Fatal(err)
	}
	entries, err := filepath.Glob(filepath.Join(cacheDir, fmt.Sprintf("%d-*.webp", id)))
	if err != nil || len(entries) != 0 {
		t.Fatalf("preview cache after purge = %v, err=%v", entries, err)
	}
}
