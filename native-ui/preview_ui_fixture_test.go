package nativeui

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

const uiPreviewFixture = "UklGRkQAAABXRUJQVlA4IDgAAACQAQCdASoQABAAASA0J7ACdLoAA5gA/tif//PE+X3//CFb/5Sv/12f/y0L/lP3/5Nl/39S7cgAAA=="

func seedCachedPreviewRepository(t *testing.T, name string) (string, store.Image, string) {
	t.Helper()
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), name)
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

func hasExpectedPreviewPixels(screenshot *image.RGBA) bool {
	if screenshot == nil {
		return false
	}
	// Sample the four known fixture quadrants in the actual tester screenshot.
	// The points lie well inside the centered image, not on scaled edges.
	samples := []struct {
		point [2]int
		want  color.RGBA
	}{{point: [2]int{680, 230}, want: color.RGBA{R: 255, A: 255}}, {point: [2]int{800, 230}, want: color.RGBA{G: 255, A: 255}}, {point: [2]int{680, 350}, want: color.RGBA{B: 255, A: 255}}, {point: [2]int{800, 350}, want: color.RGBA{R: 255, G: 255, A: 255}}}
	for _, sample := range samples {
		if !image.Pt(sample.point[0], sample.point[1]).In(screenshot.Bounds()) {
			return false
		}
		got := screenshot.RGBAAt(sample.point[0], sample.point[1])
		if got.A != 255 || absInt(int(got.R)-int(sample.want.R)) > 24 || absInt(int(got.G)-int(sample.want.G)) > 24 || absInt(int(got.B)-int(sample.want.B)) > 24 {
			return false
		}
	}
	// A fixed point outside the preview must not match any bright fixture color.
	background := screenshot.RGBAAt(500, 150)
	return background.A == 255 && absInt(int(background.R)-244) <= 8 && absInt(int(background.G)-244) <= 8 && absInt(int(background.B)-244) <= 8
}
