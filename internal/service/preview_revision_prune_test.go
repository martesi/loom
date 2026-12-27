//go:build linux || windows

package service

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/webp"

	"loom/internal/store"
)

func TestNativeRescanPrunesOnlyObsoleteTiersOfChangedSource(t *testing.T) {
	path := t.TempDir()
	changed, neighbor := filepath.Join(path, "change.png"), filepath.Join(path, "keep.png")
	red, green, blue := color.RGBA{R: 214, A: 255}, color.RGBA{G: 214, A: 255}, color.RGBA{B: 214, A: 255}
	write := func(path string, fill color.RGBA) {
		t.Helper()
		img := image.NewRGBA(image.Rect(0, 0, 800, 400))
		draw.Draw(img, img.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
		var data bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(changed, red)
	write(neighbor, blue)
	application := &ImageService{}
	if count, err := application.RescanNativeRepositoryContext(t.Context(), path); err != nil || count != 2 {
		t.Fatalf("register two sources: %d / %v", count, err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil {
		repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	path = repo.Path
	byName := map[string]int64{}
	for _, r := range rows {
		byName[filepath.Base(r.FilePath)] = r.ID
	}
	session, err := OpenPreviewSession(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { <-session.Close() })
	render := func(name string, tier int, fill color.RGBA) string {
		t.Helper()
		id := byName[name]
		result, err := session.LookupRendition(t.Context(), PreviewRequest{ImageID: id, Tier: tier})
		if err != nil || result.Outcome != PreviewReady || result.Image == nil {
			t.Fatalf("render %s at %d: %v / %v", name, tier, result.Outcome, err)
		}
		if got := color.RGBAModel.Convert(result.Image.At(100, 100)).(color.RGBA); got.A != 255 ||
			int(got.R)-int(fill.R) > 24 || int(fill.R)-int(got.R) > 24 ||
			int(got.G)-int(fill.G) > 24 || int(fill.G)-int(got.G) > 24 ||
			int(got.B)-int(fill.B) > 24 || int(fill.B)-int(got.B) > 24 {
			t.Fatalf("%s at %d has stale pixels: %v, expected %v", name, tier, got, fill)
		}
		rel, err := previewCacheName(id, tier, result.Revision)
		if err != nil {
			t.Fatal(err)
		}
		stored := filepath.Join(systemBudgetTestCache(t, path), "thumbs", filepath.Base(rel))
		data, err := os.ReadFile(stored)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := webp.Decode(bytes.NewReader(data))
		if err != nil || decoded.Bounds() != result.Image.Bounds() {
			t.Fatalf("stored %s tier %d: %v", name, tier, err)
		}
		return stored
	}
	var old, keep []string
	for _, tier := range []int{320, 1280} {
		old = append(old, render("change.png", tier, red))
		keep = append(keep, render("keep.png", tier, blue))
	}
	unrelated := filepath.Join(filepath.Dir(keep[0]), fmt.Sprintf("%d-320-0000000000000000.webp", byName["keep.png"]))
	bytesToKeep, err := os.ReadFile(keep[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unrelated, bytesToKeep, 0o600); err != nil {
		t.Fatal(err)
	}
	keep = append(keep, unrelated)
	info, err := os.Stat(changed)
	if err != nil {
		t.Fatal(err)
	}
	write(changed, green)
	if err := os.Chtimes(changed, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	sameStat, err := os.Stat(changed)
	if err != nil || sameStat.Size() != info.Size() || !sameStat.ModTime().Equal(info.ModTime()) {
		t.Fatalf("fixture must keep source size and mtime: %v", err)
	}
	if count, err := application.RescanNativeRepositoryContext(t.Context(), path); err != nil || count != 1 {
		t.Fatalf("rescan one replacement: %d / %v", count, err)
	}
	for _, name := range old {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Fatalf("obsolete preview remains: %s / %v", name, err)
		}
	}
	for _, name := range keep {
		if _, err := os.Stat(name); err != nil {
			t.Fatalf("unrelated preview changed: %s / %v", name, err)
		}
	}
	for _, tier := range []int{320, 1280} {
		render("change.png", tier, green)
		render("keep.png", tier, blue)
	}
}
