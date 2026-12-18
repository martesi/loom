//go:build linux || windows

package service

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/gav1d/avif"
	vpxwebp "github.com/gen2brain/vpx/webp"

	"loom/internal/store"
)

func TestLightboxModernStillUsesSelectedBudget(t *testing.T) {
	for _, tc := range []struct {
		ext    string
		width  int
		height int
		alpha  uint8
	}{
		{".avif", 4300, 3000, 255},
		{".webp", 4000, 3000, 128},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			t.Setenv("PATH", t.TempDir())
			dir := t.TempDir()
			bounds := image.Rect(0, 0, tc.width, tc.height)
			pixels := image.NewNRGBA(bounds)
			draw.Draw(pixels, bounds, image.NewUniform(color.NRGBA{R: 230, G: 30, B: 20, A: tc.alpha}), image.Point{}, draw.Src)
			var encoded bytes.Buffer
			var err error
			if tc.ext == ".avif" {
				err = avif.Encode(&encoded, pixels, avif.EncodeOptions{Quality: 85, Speed: 10, Threads: 1})
			} else {
				err = vpxwebp.Encode(&encoded, pixels, vpxwebp.EncodeOptions{Quality: 80, Method: 0, Threads: 1})
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.ext == ".webp" {
				size := image.Config{Width: tc.width, Height: tc.height}
				if !validLargeWebPFrame(encoded.Bytes(), size) {
					t.Fatal("frame and canvas agree")
				}
				size.Width--
				if validLargeWebPFrame(encoded.Bytes(), size) {
					t.Fatal("frame and canvas disagree")
				}
				exif := webpTestChunk("EXIF", webpDescriptionEXIF())
				withEXIF := webpEXIFTestFixture(encoded.Bytes(), bounds.Size(), 0x08, exif)
				if pixels, _ := decodeSelectedLightboxOriginal(t.Context(), withEXIF, tc.ext, nil); pixels == nil || pixels.Bounds() != bounds {
					t.Fatal("no-op EXIF changed selected large-frame admission")
				}
			}
			if got := decodeLightboxStill(encoded.Bytes(), tc.ext); got != nil {
				t.Fatal("the background preview path admitted the selected-only budget")
			}
			path := filepath.Join(dir, "detail"+tc.ext)
			if err := os.WriteFile(path, encoded.Bytes(), 0600); err != nil {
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
				t.Fatalf("register original: %d / %v", len(rows), err)
			}
			row := rows[0]
			s, err := OpenPreviewSession(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { <-s.Close() }()
			request := PreviewRequest{ImageID: row.ID, Tier: 640}
			got, err := s.LookupLightboxRendition(t.Context(), request, row.FilePath, row.SourceRevision, row.SourceFingerprint)
			if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != bounds {
				t.Fatalf("selected Lightbox original did not retain %v: %v / %v", bounds, got.Outcome, err)
			}
			sample := color.NRGBAModel.Convert(got.Image.At(tc.width-2, tc.height-2)).(color.NRGBA)
			if sample.R < 200 || sample.G > 65 || sample.A != tc.alpha {
				t.Fatalf("original pixel / alpha changed: %+v", sample)
			}
			s.ParkLightboxOriginal(nil)
			reopened, err := s.LookupLightboxRendition(t.Context(), request, row.FilePath, row.SourceRevision, row.SourceFingerprint)
			if err != nil || reopened.Image != got.Image {
				t.Fatalf("reopen did not retain original pixels: %v / %v", reopened.Outcome, err)
			}
			if _, sharesPixels := got.Image.(*image.RGBA); !sharesPixels {
				t.Fatalf("selected still cannot share the renderer's RGBA buffer: %T", got.Image)
			}
		})
	}
}
