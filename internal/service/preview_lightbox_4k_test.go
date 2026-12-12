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

	"loom/internal/store"
)

func TestLightboxSelected4KPNGKeepsOriginalPixels(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	bounds := image.Rect(0, 0, 4096, 2160)
	original := image.NewRGBA(bounds)
	red, blue := color.RGBA{R: 230, A: 255}, color.RGBA{B: 200, A: 255}
	original.SetRGBA(3200, 1450, red)
	original.SetRGBA(3201, 1450, blue)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, original); err != nil {
		t.Fatal(err)
	}
	if decodeLightboxPNG(encoded.Bytes()) != nil {
		t.Fatal("a regular poster obtained the selected original's larger decode budget")
	}
	if err := os.WriteFile(filepath.Join(dir, "detail.png"), encoded.Bytes(), 0600); err != nil {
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
		t.Fatalf("registered PNG: %v, %v", rows, err)
	}
	row := rows[0]
	preview, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { <-preview.Close() }()
	got, err := preview.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: row.ID, Tier: 640}, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != bounds {
		t.Fatalf("Lightbox lost the 4K original: outcome %v, error %v", got.Outcome, err)
	}
	if left, right := got.Image.At(3200, 1450), got.Image.At(3201, 1450); left != red || right != blue {
		t.Fatalf("Lightbox lost adjacent original pixels: %v / %v", left, right)
	}
}
