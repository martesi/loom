//go:build linux

package service

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestPickerCopyLookupPreservesOrdinaryWarmCacheOutsideEncodeEligibility(t *testing.T) {
	t.Run("larger than encoder source cap", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "large.png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		source := image.NewGray16(image.Rect(0, 0, 2048, 2048))
		encoder := png.Encoder{CompressionLevel: png.NoCompression}
		if err, closeErr := encoder.Encode(file, source), file.Close(); err != nil || closeErr != nil {
			t.Fatalf("write ordinary large PNG: %v / %v", err, closeErr)
		}
		if info, err := os.Stat(path); err != nil || info.Size() <= scannedPNGByteLimit {
			t.Fatalf("file did not exceed the encode cap: %v / %v", info, err)
		}
		root, id, active, _ := importOwnedPickerCopyFixture(t, path)
		assertPickerOrdinaryWarm(t, root, id, active, 1)
	})
	t.Run("legitimately rescanned revision", func(t *testing.T) {
		root, id, active, _ := ownedPickerCopyFixture(t)
		if err := os.WriteFile(active, scannedPNGPixel(t, color.RGBA{B: 245, A: 255}), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := (&ImageService{}).RescanRepositoryContext(t.Context(), root); err != nil {
			t.Fatal(err)
		}
		repo, err := store.Bootstrap(root)
		if err != nil {
			t.Fatal(err)
		}
		asset, err := repo.GetImageByID(id)
		if closeErr := repo.Close(); err != nil || closeErr != nil || asset.SourceRevision != 2 {
			t.Fatalf("Rescan did not advance the source revision: %+v / %v / %v", asset, err, closeErr)
		}
		assertPickerOrdinaryWarm(t, root, id, active, asset.SourceRevision)
	})
}

func assertPickerOrdinaryWarm(t *testing.T, root string, id int64, active string, rev int64) {
	t.Helper()
	_, revision := seedPickerCopyWarmCache(t, root, id, active, rev, previewFixture(t))
	s, err := OpenPreviewSession(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseError()
	result, handled, err := s.lookupPickerCopyPNG(t.Context(), PreviewRequest{ImageID: id, Tier: 640},
		func(context.Context, []byte, int, int) ([]byte, error) {
			t.Fatal("existing ordinary cache wrongly started the encoder")
			return nil, nil
		})
	if err != nil || !handled || result.Outcome != PreviewReady || result.Image == nil || result.Revision != revision {
		t.Fatalf("ordinary warm cache no longer displays: %+v handled=%t / %v", result, handled, err)
	}
}
