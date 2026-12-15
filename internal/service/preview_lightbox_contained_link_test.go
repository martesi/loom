//go:build linux || windows

package service

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gen2brain/gav1d/avif"

	"loom/internal/store"
)

func TestLightboxContainedLinkKeepsFullDetailAndChecksCurrentSource(t *testing.T) {
	for _, test := range []struct {
		name, ext string
		relative  bool
	}{
		{"absolute-jpeg", ".jpg", false}, {"relative-png", ".png", true}, {"relative-avif", ".avif", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := t.TempDir()
			target := filepath.Join(path, "original"+test.ext)
			link := filepath.Join(path, "linked"+test.ext)
			writeContainedLinkImage(t, target, test.ext, color.RGBA{R: 220, A: 255})
			literal := target
			if test.relative {
				literal = filepath.Base(target)
			}
			if err := os.Symlink(literal, link); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			repo, err := store.Bootstrap(path)
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			var id int64
			if err := repo.DB.QueryRow("SELECT id FROM images WHERE file_path = ?", link).Scan(&id); err != nil {
				t.Fatal(err)
			}
			session, err := OpenPreviewSession(path)
			if err != nil {
				t.Fatal(err)
			}
			defer session.CloseError()
			req := PreviewRequest{ImageID: id, Tier: 640, RequestID: 17, Version: 2}
			row, err := repo.GetImageByID(id)
			if err != nil {
				t.Fatal(err)
			}
			lookup := func(row store.Image) (PreviewResult, error) {
				return session.LookupLightboxRendition(t.Context(), req, link, row.SourceRevision, row.SourceFingerprint)
			}
			assertDetails := func(row store.Image, red bool) {
				t.Helper()
				got, err := lookup(row)
				if err != nil || got.Image == nil || got.ThumbnailOnly || !got.ViewOnly ||
					got.OriginalReason != "" || got.RequestID != req.RequestID || got.Version != req.Version ||
					got.Image.Bounds() != image.Rect(0, 0, 1000, 750) {
					t.Fatalf("expected view-only original pixels: %+v / %v", got, err)
				}
				pixel := color.NRGBAModel.Convert(got.Image.At(500, 375)).(color.NRGBA)
				if (!red && (pixel.B < 180 || pixel.R > 50)) || (red && (pixel.R < 180 || pixel.B > 50)) {
					t.Fatal("incorrect approved original pixels")
				}
			}
			assertDetails(row, true)
			before, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			writeContainedLinkImage(t, target, test.ext, color.RGBA{B: 220, A: 255})
			if err := os.Chtimes(target, before.ModTime().Add(time.Second), before.ModTime().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if got, _ := lookup(row); got.Image != nil {
				t.Fatal("changed bytes rendered against the old catalog row")
			}
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			current, err := repo.GetImageByID(id)
			if err != nil || current.SourceRevision <= row.SourceRevision {
				t.Fatalf("changed row not recorded: %v", err)
			}
			assertDetails(current, false)
			if got, _ := lookup(row); got.Image != nil {
				t.Fatal("obsolete displayed catalog row rendered current source")
			}
			outside := filepath.Join(t.TempDir(), "external"+test.ext)
			writeContainedLinkImage(t, outside, test.ext, color.RGBA{G: 220, A: 255})
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			current, err = repo.GetImageByID(id)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := lookup(current); got.Image != nil || got.OriginalReason != LightboxOriginalLink {
				t.Fatalf("out-of-repo link not denied with the right reason: %+v", got)
			}
		})
	}
}

func writeContainedLinkImage(t *testing.T, path, ext string, fill color.RGBA) {
	t.Helper()
	pixels := image.NewRGBA(image.Rect(0, 0, 1000, 750))
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	switch ext {
	case ".jpg":
		err = jpeg.Encode(file, pixels, nil)
	case ".avif":
		err = avif.Encode(file, pixels, avif.EncodeOptions{Quality: 90, Speed: 10, Threads: 1})
	default:
		err = png.Encode(file, pixels)
	}
	if err = errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestLightboxNormalFallbackDistinguishesSizeFromCodec(t *testing.T) {
	for _, reason := range []LightboxOriginalReason{LightboxOriginalSize, LightboxOriginalCodec} {
		t.Run(string(reason), func(t *testing.T) {
			repo, _, id, _, oldCache := snapshotFixture(t)
			source := filepath.Join(repo.Path, "source.png")
			if reason == LightboxOriginalSize {
				if err := os.Truncate(source, scannedPNGByteLimit+1); err != nil {
					t.Fatal(err)
				}
			} else {
				file, err := os.Create(source)
				if err != nil {
					t.Fatal(err)
				}
				// A valid PNG whose dimensions cross the original decode guard.
				if err := errors.Join(png.Encode(file, image.NewGray(image.Rect(0, 0, maxPreviewAxis+1, 1))), file.Close()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			row, err := repo.GetImageByID(id)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			token := previewRevision(source, info.Size(), info.ModTime(), row.SourceRevision)
			name, err := previewCacheName(id, 640, token)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(oldCache); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repo.Path, name), previewFixture(t), 0600); err != nil {
				t.Fatal(err)
			}
			session, err := OpenPreviewSession(repo.Path)
			if err != nil {
				t.Fatal(err)
			}
			defer session.CloseError()
			got, err := session.LookupLightboxRendition(t.Context(), PreviewRequest{ImageID: id, Tier: 640},
				source, row.SourceRevision, row.SourceFingerprint)
			if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.ThumbnailOnly ||
				got.OriginalReason != reason {
				t.Fatalf("incorrect ordinary fallback reason: %+v / %v", got, err)
			}
		})
	}
}
