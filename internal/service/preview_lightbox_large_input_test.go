//go:build linux || windows

package service

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestLightboxFullOriginalAfterPreviewingLargeOrientedJPEG(t *testing.T) {
	const width, height = 8400, 1050 // Wider than both old JPEG decoder paths.
	encoded := largeLightboxJPEGFixture(t, width, height)
	want := image.Rect(0, 0, height, width)
	decoded, err := jpeg.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	samples := []image.Point{{18, 29}, {height - 2, width - 3}}
	expected := make([]color.Color, len(samples))
	for i, p := range samples {
		expected[i] = color.RGBAModel.Convert(decoded.At(p.Y, height-1-p.X))
	}
	decoded = nil

	for _, linked := range []bool{false, true} {
		name := "regular"
		if linked {
			name = "linked"
		}
		t.Run(name, func(t *testing.T) {
			path := t.TempDir()
			source := filepath.Join(path, "original.jpg")
			target := source
			if linked {
				target = filepath.Join(t.TempDir(), "original.jpg")
			}
			if err := os.WriteFile(target, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			if linked {
				if err := os.Symlink(target, source); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			repo, err := store.Bootstrap(path)
			if err != nil {
				t.Fatal(err)
			}
			defer repo.Close()
			if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
				t.Fatal(err)
			}
			rows, err := repo.ListImages()
			if err != nil || len(rows) != 1 {
				t.Fatalf("expected one fixture, got %d / %v", len(rows), err)
			}
			row := rows[0]
			preview, err := OpenPreviewSession(path)
			if err != nil {
				t.Fatal(err)
			}
			defer preview.CloseError()
			req := PreviewRequest{ImageID: row.ID, Tier: 640, RequestID: 1}
			prefetched, _ := preview.PrefetchLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
			if prefetched.Image != nil && prefetched.Image.Bounds() == want {
				t.Fatal("prefetch loaded the full original")
			}

			req.RequestID++
			got, err := preview.LookupLightboxRendition(t.Context(), req, row.FilePath, row.SourceRevision, row.SourceFingerprint)
			if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds() != want ||
				got.ThumbnailOnly || got.OriginalIssue != "" || got.ViewOnly != linked {
				t.Fatalf("expected verified original after prefetch, got outcome=%d issue=%v thumbnail=%t error=%v", got.Outcome, got.OriginalIssue, got.ThumbnailOnly, err)
			}
			for i, p := range samples {
				if c := color.RGBAModel.Convert(got.Image.At(p.X, p.Y)); c != expected[i] {
					t.Errorf("oriented sRGB pixel at %v: got %v, want %v", p, c, expected[i])
				}
			}
			t.Logf("original %dx%d; compressed %d bytes, returned RGBA %d bytes", width, height, len(encoded), want.Dx()*want.Dy()*4)
		})
	}
}

func largeLightboxJPEGFixture(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	prng := rand.New(rand.NewPCG(29, 71))
	for i := 0; i < len(img.Pix); i += 4 {
		bits := prng.Uint32()
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(bits), byte(bits>>8), byte(bits>>16), 255
	}
	var data bytes.Buffer
	if err := jpeg.Encode(&data, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	if data.Len() <= scannedPNGByteLimit {
		t.Fatalf("fixture is %d bytes; extend it past the old 8 MiB limit", data.Len())
	}
	profile, err := os.ReadFile("testdata/sRGB-v2-micro.icc")
	if err != nil || !knownSRGBColorProfile(profile) {
		t.Fatalf("expected the existing sRGB fixture: %v", err)
	}
	icc := append([]byte("ICC_PROFILE\x00\x01\x01"), profile...)
	exif := append([]byte("Exif\x00\x00"), 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0,
		0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0)
	profiled := insertCanvasJPEGTestSegment(data.Bytes(), 0xe2, icc, 2)
	return insertCanvasJPEGTestSegment(profiled, 0xe1, exif, 2)
}

func TestLightboxOriginalBusyDoesNotBlockAnotherPreview(t *testing.T) {
	repo, _, id, token, _ := snapshotFixture(t)
	session, err := OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.CloseError()
	row, err := repo.GetImageByID(id)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := previewCacheName(id, 640, token)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo.Path, cache), previewFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	lightboxOriginalWork <- struct{}{}
	defer func() { <-lightboxOriginalWork }()
	request := PreviewRequest{ImageID: id, Tier: 640, RequestID: 3, Version: 12}
	// Leave one ordinary worker slot free. The selected request must return
	// without consuming that remaining slot while the original lane is busy.
	if err := session.inner.admit(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		<-previewSessionGlobalSlots
		<-session.inner.slots
		session.inner.work.Done()
	}()
	selected, err := session.LookupLightboxRendition(t.Context(), request, row.FilePath, row.SourceRevision, row.SourceFingerprint)
	if err != errPreviewSessionBusy || selected.Outcome != PreviewBusy || selected.OriginalIssue != "" || selected.RequestID != request.RequestID {
		t.Fatalf("busy original became a failure or lost identity: %+v / %v", selected, err)
	}
	if ready, err := session.Lookup(t.Context(), request); err != nil || ready.Outcome != PreviewReady || ready.Image == nil {
		t.Fatalf("unrelated cached preview could not run during selection wait: %v / %v", ready.Outcome, err)
	}
}
