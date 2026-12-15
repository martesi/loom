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
					got.RequestID != req.RequestID || got.Version != req.Version ||
					got.Image.Bounds() != image.Rect(0, 0, 1000, 750) {
					t.Fatalf("expected view-only original pixels: %+v / %v", got, err)
				}
				pixel := color.NRGBAModel.Convert(got.Image.At(500, 375)).(color.NRGBA)
				if (!red && (pixel.B < 180 || pixel.R > 50)) || (red && (pixel.R < 180 || pixel.B > 50)) {
					t.Fatal("incorrect approved original pixels")
				}
			}
			assertDetails(row, true)
			session.ParkLightboxOriginal(nil)
			assertDetails(row, true)
			session.inner.lightboxOriginals.mu.Lock()
			retained := session.inner.lightboxOriginals.pixels
			session.inner.lightboxOriginals.mu.Unlock()
			if retained != nil {
				t.Fatal("a linked original entered the regular-image reopen cache")
			}
			before, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if test.ext == ".jpg" {
				original, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				changed := append([]byte(nil), original...)
				// Change one COM payload byte, preserving JPEG validity, pixels and length.
				changed[6] ^= 1
				if err := os.WriteFile(target, changed, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(target, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
				got, err := session.lookupContainedLinkedOriginal(t.Context(), req, previewSnapshotRow{path: link, revision: row.SourceRevision, fingerprint: row.SourceFingerprint})
				if got.Image != nil || !errors.Is(err, errPreviewSnapshotStale) {
					t.Fatalf("same-length, same-mtime change escaped the new source verification: %v / %v", got.Outcome, err)
				}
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
			relay := filepath.Join(path, "relay")
			if err := os.Symlink(target, relay); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(relay, link); err != nil {
				t.Fatal(err)
			}
			if got, _ := lookup(current); got.Image != nil || got.ViewOnly {
				t.Fatal("a symlink chain entered the selected original path")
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
			if got, _ := lookup(current); got.Image != nil || got.ViewOnly {
				t.Fatalf("out-of-repo original returned: %+v", got)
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
	if ext == ".jpg" {
		jpg, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		comment := []byte{0xff, 0xfe, 0, 3, 'a'}
		withComment := append(append(append([]byte(nil), jpg[:2]...), comment...), jpg[2:]...)
		if err := os.WriteFile(path, withComment, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
