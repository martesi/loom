//go:build linux || windows

package service

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLightboxRenditionRejectsChangedJPEGWithWarmCache(t *testing.T) {
	dir := t.TempDir()
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	path := filepath.Join(repo.Path, "phone.jpg")
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewGray(image.Rect(0, 0, 48, 32)), nil); err != nil {
		t.Fatal(err)
	}
	// A legal COM segment changes the file bytes without changing its size
	// or its pixels, or giving the decoder a different structural input.
	plain := encoded.Bytes()
	comment := []byte{0xff, 0xfe, 0, 3, 'a'}
	first := bytes.Join([][]byte{plain[:2], comment, plain[2:]}, nil)
	if err := os.WriteFile(path, first, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("registered images = %d, %v", len(rows), err)
	}
	row := rows[0]
	source, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	rev := previewSource{path: row.FilePath, size: source.Size(), modTime: source.ModTime(), revision: row.SourceRevision}
	cache := renditionCachePath(filepath.Join(repo.Path, ".loom", "thumbs"), row.ID, 640, rev)
	if err := os.WriteFile(cache, previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-session.Close() })
	req := PreviewRequest{ImageID: row.ID, Tier: 640}
	warm, err := session.PrefetchLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || warm.Image == nil {
		t.Fatalf("prefetch did not establish a warm cached image: %v / %v", warm.Outcome, err)
	}
	original, err := session.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || original.Outcome != PreviewReady || original.Image == nil || original.Image == warm.Image {
		t.Fatalf("first original = %+v / %v", original, err)
	}
	session.ParkLightboxOriginal(nil)
	reopened, err := session.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || reopened.Image != original.Image {
		t.Fatalf("reopen did not share the original buffer: %+v / %v", reopened, err)
	}
	session.ParkLightboxOriginal(nil)
	changed := bytes.Clone(first)
	changed[6] = 'b'
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, source.ModTime(), source.ModTime()); err != nil {
		t.Fatal(err)
	}
	result, err := session.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if result.Outcome != PreviewMiss || result.Image != nil || !errors.Is(err, errPreviewSnapshotStale) {
		t.Fatalf("a changed file reused old source identity or cached pixels: %+v / %v", result, err)
	}
	key := lightboxOriginalKey{row.ID, previewSnapshotRow{path: row.FilePath, revision: row.SourceRevision, fingerprint: row.SourceFingerprint}}
	if session.inner.lightboxOriginals.reuse(session.inner.lightboxOriginals.selectSource(t.Context(), key), false) != nil {
		t.Fatal("changed bytes left the stale original in the reopen cache")
	}
}
