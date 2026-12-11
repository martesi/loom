//go:build linux || windows

package service

import (
	"bytes"
	"image/color"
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
}
