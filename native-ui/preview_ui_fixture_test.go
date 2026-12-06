package nativeui

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	xdraw "golang.org/x/image/draw"

	"loom/internal/store"
)

const uiPreviewFixture = "UklGRnYAAABXRUJQVlA4WAoAAAAQAAAADwAABwAAQUxQSBIAAAABDzD/ERFCLJjMX7ozhYj+Rw5WUDggPgAAALABAJ0BKhAACAABIDQnsAJ0R/+CQAAA/vVq//8Fh//rT/+sB7/057AsP/+OewLDNP+nwt7g6B//T4W9vgAA"

func seedCachedPreviewRepository(t *testing.T, name string) (string, store.Image, string) {
	t.Helper()
	isolateConfigDir(t)
	return seedCachedPreviewRepositoryAt(t, filepath.Join(t.TempDir(), name))
}

func seedCachedPreviewRepositoryAt(t *testing.T, repoPath string) (string, store.Image, string) {
	t.Helper()
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "fixture.png"), color.RGBA{R: 70, G: 130, B: 210, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		_ = repo.Close()
		t.Fatalf("registered assets: %d, %v", len(images), err)
	}
	asset := images[0]
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repoPath, asset, seedPreviewCache(t, repoPath, asset, previewTier)
}

func seedCachedVideoRepository(t *testing.T, name string) (string, store.Image, string) {
	t.Helper()
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(repoPath, "fixture.mp4")
	if err := os.WriteFile(source, []byte("synthetic local video source for cache-only UI test"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		_ = repo.Close()
		t.Fatalf("registered video assets: %d, %v", len(images), err)
	}
	asset := images[0]
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return repoPath, asset, seedPreviewCache(t, repoPath, asset, 320)
}

func seedPreviewCache(t *testing.T, repoPath string, asset store.Image, tier int) string {
	t.Helper()
	info, err := os.Stat(asset.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	version := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s", asset.FilePath, info.Size(), info.ModTime().UnixNano(), asset.SourceRevision, "webp-v1")))
	token := hex.EncodeToString(version[:8])
	cachePath := filepath.Join(repoPath, ".loom", "thumbs", fmt.Sprintf("%d-%d-%s.webp", asset.ID, tier, token))
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, mustPreviewFixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	return cachePath
}

func mustPreviewFixture(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(uiPreviewFixture)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func hasExpectedPreviewBitmap(bitmap *image.RGBA) bool {
	if bitmap == nil || bitmap.Bounds().Dx() != previewBitmapSide || bitmap.Bounds().Dy() != previewBitmapSide {
		return false
	}
	opaqueSamples := []struct {
		point [2]int
		want  color.RGBA
	}{{point: [2]int{48, 144}, want: color.RGBA{R: 255, A: 255}}, {point: [2]int{144, 144}, want: color.RGBA{G: 255, A: 255}}}
	for _, sample := range opaqueSamples {
		got := bitmap.RGBAAt(sample.point[0], sample.point[1])
		if got.A != 255 || absInt(int(got.R)-int(sample.want.R)) > 24 || absInt(int(got.G)-int(sample.want.G)) > 24 || got.B > 24 {
			return false
		}
	}
	for _, point := range [][2]int{{288, 144}, {48, 48}, {48, 335}} {
		if got := bitmap.RGBAAt(point[0], point[1]); got.A != 0 {
			return false
		}
	}
	return true
}

func hasExpectedPreviewPixels(screenshot *image.RGBA) bool {
	if screenshot == nil {
		return false
	}
	// The 16×8 fixture is centered inside the square bitmap. It has opaque red
	// and green regions on the left and a transparent region on the right.
	samples := []struct {
		point [2]int
		want  color.RGBA
	}{{point: [2]int{640, 231}, want: color.RGBA{R: 255, A: 255}}, {point: [2]int{710, 270}, want: color.RGBA{G: 255, A: 255}}, {point: [2]int{800, 270}, want: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, {point: [2]int{640, 230}, want: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, {point: [2]int{640, 352}, want: color.RGBA{R: 255, A: 255}}, {point: [2]int{640, 353}, want: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, {point: [2]int{617, 270}, want: color.RGBA{R: 255, G: 255, B: 255, A: 255}}, {point: [2]int{618, 270}, want: color.RGBA{R: 255, A: 255}}, {point: [2]int{730, 270}, want: color.RGBA{G: 255, A: 255}}, {point: [2]int{748, 270}, want: color.RGBA{R: 255, G: 255, B: 255, A: 255}}}
	for _, sample := range samples {
		if !image.Pt(sample.point[0], sample.point[1]).In(screenshot.Bounds()) {
			return false
		}
		got := screenshot.RGBAAt(sample.point[0], sample.point[1])
		if got.A != sample.want.A || absInt(int(got.R)-int(sample.want.R)) > 24 || absInt(int(got.G)-int(sample.want.G)) > 24 || absInt(int(got.B)-int(sample.want.B)) > 24 {
			return false
		}
	}
	// A fixed point outside the preview must not match any bright fixture color.
	background := screenshot.RGBAAt(500, 150)
	return background.A == 255 && absInt(int(background.R)-244) <= 8 && absInt(int(background.G)-244) <= 8 && absInt(int(background.B)-244) <= 8
}

func assertPreviewScreenshotRejectsShiftAndScale(t *testing.T, screenshot *image.RGBA) {
	t.Helper()
	viewport := image.Rect(300, 162, 1200, 422).Intersect(screenshot.Bounds())
	shifted := image.NewRGBA(screenshot.Bounds())
	draw.Draw(shifted, screenshot.Bounds(), screenshot, screenshot.Bounds().Min, draw.Src)
	draw.Draw(shifted, viewport, image.NewUniform(color.White), image.Point{}, draw.Src)
	delta := image.Pt(0, 8)
	source := viewport.Sub(delta).Intersect(viewport)
	draw.Draw(shifted, source.Add(delta), screenshot, source.Min, draw.Src)
	if hasExpectedPreviewPixels(shifted) {
		t.Fatal("fixed-position screenshot assertions accepted a deliberately shifted preview")
	}

	scaled := image.NewRGBA(screenshot.Bounds())
	draw.Draw(scaled, screenshot.Bounds(), screenshot, screenshot.Bounds().Min, draw.Src)
	draw.Draw(scaled, viewport, image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.BiLinear.Scale(scaled, image.Rect(600, 152, 880, 432), screenshot, image.Rect(618, 170, 862, 414), draw.Src, nil)
	if hasExpectedPreviewPixels(scaled) {
		t.Fatal("fixed-position screenshot assertions accepted deliberately mis-scaled preview output")
	}
}
