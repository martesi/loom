//go:build linux || windows

package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestClipboardPNGPosterRequiresCurrentOwnedBytes(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "Clipboard.png")
	original := scannedPNGPixel(t, color.RGBA{G: 240, A: 255})
	if err := os.WriteFile(source, original, 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := ImportClipboardFiles(root, []string{source}, false, 0, 0)
	if err != nil || len(ids) != 1 {
		t.Fatalf("paste PNG: %v / %v", ids, err)
	}
	id, path := ids[0], filepath.Join(root, "Clipboard.png")
	cached := previewFixture(t)
	cache, revision := seedPickerCopyWarmCacheTier(t, root, id, path, 1, 320, cached)
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	if result, handled, err := s.LookupPickerCopyPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 640}); handled || err != nil || result.Image != nil {
		t.Fatalf("Paste provenance granted Picker Copy preview access: %+v / %t / %v", result, handled, err)
	}

	request := PreviewRequest{ImageID: id, Tier: 320}
	warm, err := s.LookupPosterRendition(t.Context(), request)
	if err != nil || warm.Outcome != PreviewReady || warm.Image == nil || warm.Revision != revision {
		t.Fatalf("verified current thumbnail did not load: %+v / %v", warm, err)
	}

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := scannedPNGPixel(t, color.RGBA{R: 240, A: 255})
	if int64(len(changed)) != before.Size() || bytes.Equal(changed, original) {
		t.Fatal("the synthetic edit must keep the length but change the bytes")
	}
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	stale, err := s.LookupPosterRendition(t.Context(), request)
	if stale.Outcome != PreviewMiss || err == nil || stale.Image != nil {
		t.Fatalf("same-size, same-time changed PNG exposed stale cached pixels: %+v / %v", stale, err)
	}
	after, err := os.ReadFile(cache)
	if err != nil || !bytes.Equal(after, cached) {
		t.Fatalf("the stale lookup changed the existing cache: %v", err)
	}

	// A fresh regular replacement becomes ordinary media after an explicit
	// rescan. The old clipboard ownership must not mask its new preview.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&ImageService{}).RescanRepositoryContext(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	_, rescannedRevision := seedPickerCopyWarmCacheTier(t, root, id, path, 2, 320, cached)
	ordinary, err := s.Lookup(t.Context(), request)
	if err != nil || ordinary.Outcome != PreviewReady || ordinary.Image == nil || ordinary.Revision != rescannedRevision {
		t.Fatalf("ordinary preview cannot read the rescanned replacement: %+v / %v", ordinary, err)
	}
	rescanned, err := s.LookupPosterRendition(t.Context(), request)
	if err != nil || rescanned.Outcome != PreviewReady || rescanned.Image == nil || rescanned.Revision != rescannedRevision {
		t.Fatalf("clipboard provenance blocked the rescanned preview: %+v / %v", rescanned, err)
	}
}

func TestClipboardPNGAboveProofLimitUsesOrdinaryCachedPoster(t *testing.T) {
	source := filepath.Join(t.TempDir(), "large.png")
	file, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	fixture := image.NewGray16(image.Rect(0, 0, 2048, 2048))
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err, closeErr := enc.Encode(file, fixture), file.Close(); err != nil || closeErr != nil {
		t.Fatalf("encode: %v / %v", err, closeErr)
	}
	info, err := os.Stat(source)
	if err != nil || info.Size() <= scannedPNGByteLimit || info.Size() >= maxClipboardItemBytes {
		t.Fatalf("unexpected fixture length: %v / %v", info, err)
	}
	root := t.TempDir()
	ids, err := ImportClipboardFiles(root, []string{source}, false, 0, 0)
	if err != nil || len(ids) != 1 {
		t.Fatalf("paste: %v / %v", ids, err)
	}
	path := filepath.Join(root, "large.png")
	_, token := seedPickerCopyWarmCacheTier(t, root, ids[0], path, 1, 320, previewFixture(t))
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	request := PreviewRequest{ImageID: ids[0], Tier: 320}
	ordinary, err := s.Lookup(t.Context(), request)
	if err != nil || ordinary.Outcome != PreviewReady || ordinary.Image == nil || ordinary.Revision != token {
		t.Fatalf("ordinary cached preview unexpectedly failed: %+v / %v", ordinary, err)
	}
	poster, err := s.LookupPosterRendition(t.Context(), request)
	if err != nil || poster.Outcome != PreviewReady || poster.Image == nil || poster.Revision != token {
		t.Fatalf("clipboard ownership masked an ordinary cached preview (%d-byte PNG): %+v / %v", info.Size(), poster, err)
	}
}
