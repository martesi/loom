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

const uiPreviewFixture = "UklGRrIBAABXRUJQVlA4TKUBAAAvSsAYAA8w//M///MfeJAkbXvaSG7m8Q3GfYSBJekwQztm/IcZlgwnmWImn2BK7aFmBtnVir6q//8VOkFE/xm4baTIu8c48ArEo6+B3zFKYln3pqClSCKX0begFTAXFOLXHSyF8cCNcZEG4OywuA4KVVfJCiArU7GAgJI8+lJP/OKMT/fBAjevg1cYB7YVkFuWga2lyPi5I0HFy5YTpWIHg0RZpkniRVW9odHAKOwosWuOGdxIyn2OvaCDvhg/we6TwadPBPbqBV58MsLmMJ8yZnOWk8SRz4N+QoyPL+MnamzMvcE1rHNEr91F9GKZPVUcS9w7PhhH36suB9qPeYb/oLk6cuTiJ0wOK3m5h1cKjW6EVZCYMK7dxcKCBdgP9HkKr9gkAO2P8GKZGWVdIAatQa+1IDpt6qyorVwdy01xdW8Jkfk6xjEXmVQQ+HQdFr6OKhIN34dXWq0+0qr6EJSCeeVLH9+gvGTLyqM65PQ44ihzlTXxQKjKbAvshXgir7Lil9w4L2bvMycmjQcqXaMCO6BlY28i+FOLzbfI1vEqxAhotocAAA=="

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

func containsPreviewPixel(screenshot *image.RGBA, source image.Image) bool {
	if screenshot == nil || source == nil {
		return false
	}
	// The square bitmap is contained in the centered preview box in the Assets
	// detail pane. Search only that rendered image area, not the full screenshot.
	previewRegion := image.Rect(520, 140, 900, 430).Intersect(screenshot.Bounds())
	for y := previewRegion.Min.Y; y < previewRegion.Max.Y; y++ {
		for x := previewRegion.Min.X; x < previewRegion.Max.X; x++ {
			got := screenshot.RGBAAt(x, y)
			for sy := source.Bounds().Min.Y; sy < source.Bounds().Max.Y; sy++ {
				for sx := source.Bounds().Min.X; sx < source.Bounds().Max.X; sx++ {
					want := color.RGBAModel.Convert(source.At(sx, sy)).(color.RGBA)
					if absInt(int(got.R)-int(want.R)) <= 8 && absInt(int(got.G)-int(want.G)) <= 8 && absInt(int(got.B)-int(want.B)) <= 8 && got.A > 240 {
						return true
					}
				}
			}
		}
	}
	return false
}
