//go:build linux || windows

package service

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/gav1d/avif"

	"loom/internal/store"
)

func TestLightboxVerifiedAVIFKeepsFullDetailWithoutFFmpeg(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	pixels := image.NewNRGBA(image.Rect(0, 0, 704, 64))
	for y := range 64 {
		for x := range 704 {
			pixels.SetNRGBA(x, y, color.NRGBA{R: 230, G: 45, B: 18, A: 255})
		}
	}
	var data bytes.Buffer
	if err := avif.Encode(&data, pixels, avif.EncodeOptions{Quality: 90, Speed: 10, Threads: 1}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "image.avif"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.RegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("registered AVIF: %v, %v", rows, err)
	}
	row := rows[0]
	preview, err := OpenPreviewSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-preview.Close() }()
	got, err := preview.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640}, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != pixels.Bounds() {
		t.Fatalf("Lightbox lost the AVIF original: %v, %v", got.Outcome, err)
	}
	r, g, _, a := got.Image.At(702, 32).RGBA()
	if r < 55000 || g > 18000 || a != 65535 {
		t.Fatalf("missing original image pixels: r=%d g=%d a=%d", r, g, a)
	}
}
