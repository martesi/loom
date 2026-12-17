//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/gav1d/avif"

	"loom/internal/store"
)

func TestVerifiedVisibleCanvasCrop(t *testing.T) {
	for _, tc := range []struct {
		ext   string
		size  image.Point
		crop  image.Rectangle
		alpha uint8
	}{
		{".jpg", image.Pt(3840, 3840), image.Rect(1200, 1200, 3500, 1350), 255},
		{".webp", image.Pt(1440, 1440), image.Rect(560, 555, 1040, 960), 147},
		{".png", image.Pt(140, 100), image.Rect(25, 16, 100, 90), 147},
		{".avif", image.Pt(140, 100), image.Rect(25, 16, 100, 90), 147},
	} {
		for _, linked := range []bool{false, true} {
			location := map[bool]string{false: "regular", true: "linked"}[linked]
			t.Run(tc.ext+"/"+location, func(t *testing.T) {
				repoPath := t.TempDir()
				link := filepath.Join(repoPath, "asset"+tc.ext)
				target := link
				if linked {
					target = filepath.Join(t.TempDir(), "original"+tc.ext)
				}
				f, err := os.Create(target)
				if err != nil {
					t.Fatal(err)
				}
				source := image.NewRGBA(image.Rectangle{Max: tc.size})
				draw.Draw(source, source.Bounds(), image.NewUniform(color.NRGBA{R: 218, G: 31, B: 22, A: tc.alpha}), image.Point{}, draw.Src)
				draw.Draw(source, image.Rect(0, 0, tc.crop.Min.X, tc.size.Y), image.Black, image.Point{}, draw.Src)
				var encErr error
				switch tc.ext {
				case ".jpg":
					encErr = jpeg.Encode(f, source, nil)
				case ".webp":
					encErr = encodeStillPreviewWebP(t.Context(), f, source)
				case ".png":
					encErr = png.Encode(f, source)
				case ".avif":
					encErr = avif.Encode(f, source, avif.EncodeOptions{Quality: 90, Speed: 10, Threads: 1})
				}
				if err := errors.Join(encErr, f.Close()); err != nil {
					t.Fatal(err)
				}
				if linked {
					if err := os.Symlink(target, link); err != nil {
						t.Skipf("file symlink unavailable: %v", err)
					}
				}
				repo, err := store.Bootstrap(repoPath)
				if err != nil {
					t.Fatal(err)
				}
				defer repo.Close()
				if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
					t.Fatal(err)
				}
				rows, err := repo.ListImages()
				if err != nil || len(rows) != 1 {
					t.Fatalf("fixture rows: %d, %v", len(rows), err)
				}
				session, err := OpenPreviewSession(repo.Path)
				if err != nil {
					t.Fatal(err)
				}
				defer session.CloseError()
				req := PreviewRequest{ImageID: rows[0].ID, RequestID: 17, Version: 9}
				crop := CanvasCrop{Rect: tc.crop, SourceSize: tc.size, OutputSize: tc.crop.Size()}
				got, err := session.LookupCanvasCrop(t.Context(), req, crop)
				if err != nil || got.Outcome != PreviewReady || got.Image == nil || got.Image.Bounds().Size() != crop.OutputSize ||
					got.RequestID != req.RequestID || got.Version != req.Version || got.Revision == "" {
					t.Fatalf("crop result: %+v, %v", got, err)
				}
				p := color.NRGBAModel.Convert(got.Image.At(crop.OutputSize.X/2, crop.OutputSize.Y/2)).(color.NRGBA)
				if p.R < 195 || p.G > 60 || p.B > 60 || p.A < tc.alpha-2 || int(p.A) > int(tc.alpha)+2 {
					t.Fatalf("wrong source crop color or alpha: %v", p)
				}
				if tc.ext == ".jpg" && !linked {
					called := false
					invalid := func(_ context.Context, data []byte, request CanvasCrop, orientation int) (*image.RGBA, error) {
						if orientation != 1 || request != crop || len(data) == 0 {
							t.Fatal("bad platform decoder inputs")
						}
						called = true
						return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
					}
					if fallback, err := session.LookupCanvasCropWithJPEGDecoder(t.Context(), req, crop, invalid); err != nil || fallback.Image == nil || fallback.Image.Bounds().Size() != crop.OutputSize || !called {
						t.Fatalf("invalid accelerated geometry leaked instead of Go fallback: %+v, %v", fallback, err)
					}
					cleanup := func(context.Context, []byte, CanvasCrop, int) (*image.RGBA, error) {
						return nil, &renditionCleanupError{os.ErrPermission}
					}
					if failed, err := session.LookupCanvasCropWithJPEGDecoder(t.Context(), req, crop, cleanup); !failed.CleanupFailed || failed.Outcome != PreviewFailed || failed.Image != nil || !errors.Is(err, os.ErrPermission) {
						t.Fatalf("cleanup failure was masked by portable fallback: %+v %v", failed, err)
					}
					replace := func(_ context.Context, data []byte, _ CanvasCrop, _ int) (*image.RGBA, error) {
						info, err := os.Stat(target)
						if err != nil {
							t.Fatal(err)
						}
						data = append([]byte(nil), data...)
						data[len(data)-1] ^= 1
						if err := os.WriteFile(target, data, 0600); err != nil {
							t.Fatal(err)
						}
						if err := os.Chtimes(target, info.ModTime(), info.ModTime()); err != nil {
							t.Fatal(err)
						}
						return image.NewRGBA(image.Rectangle{Max: crop.OutputSize}), nil
					}
					if stale, err := session.LookupCanvasCropWithJPEGDecoder(t.Context(), req, crop, replace); stale.Image != nil || !errors.Is(err, errPreviewSnapshotStale) {
						t.Fatalf("same-stat ordinary source change published crop: %+v, %v", stale, err)
					}
					return
				}

				crop.SourceSize.X--
				if got, err := session.LookupCanvasCrop(t.Context(), req, crop); got.Image != nil || !errors.Is(err, ErrCanvasCropSourceSize) {
					t.Fatalf("dimension mismatch was not rejected: %+v,%v", got, err)
				}
				crop.SourceSize = tc.size
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if got, err := session.LookupCanvasCrop(ctx, req, crop); got.Image != nil || got.Outcome != PreviewCanceled || !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled crop got %+v,%v", got, err)
				}
				crop.OutputSize = image.Pt(4097, 32)
				if got, err := session.LookupCanvasCrop(t.Context(), req, crop); got.Image != nil || !errors.Is(err, ErrCanvasCropBounds) {
					t.Fatalf("unbounded output got %+v,%v", got, err)
				}
			})
		}
	}
}

func TestDrawCanvasCropExactSourceOffset(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 7))
	for y := 0; y < 7; y++ {
		for x := 0; x < 8; x++ {
			src.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 24), A: 255})
		}
	}
	crop := CanvasCrop{Rect: image.Rect(3, 2, 7, 5), SourceSize: src.Bounds().Size(), OutputSize: image.Pt(4, 3)}
	got := drawCanvasCrop(src, crop)
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			if got.At(x, y) != src.At(x+3, y+2) {
				t.Fatalf("crop pixel %d,%d shifted", x, y)
			}
		}
	}
}

func TestVisibleCanvasCropWebPRequiresRecognizedMetadata(t *testing.T) {
	raw := previewFixture(t)
	size := image.Pt(75, 100)
	profile, err := os.ReadFile("testdata/sRGB-v2-micro.icc")
	if err != nil {
		t.Fatal(err)
	}
	extended := webpEXIFTestFixture(raw, size, 0x20)
	withProfile := func(icc []byte) []byte {
		data := append(bytes.Clone(extended[:30]), webpTestChunk("ICCP", icc)...)
		data = append(data, extended[30:]...)
		binary.LittleEndian.PutUint32(data[4:8], uint32(len(data)-8))
		return data
	}
	altered := bytes.Clone(profile)
	altered[310] ^= 1
	identity := webpDescriptionEXIF()
	rotated := bytes.Clone(identity)
	copy(rotated[10:22], []byte{0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0})
	for _, tc := range []struct {
		name  string
		data  []byte
		ready bool
	}{
		{"known sRGB", withProfile(profile), true},
		{"unknown ICC", withProfile(altered), false},
		{"identity EXIF", webpEXIFTestFixture(raw, size, 0x08, webpTestChunk("EXIF", identity)), true},
		{"rotated EXIF", webpEXIFTestFixture(raw, size, 0x08, webpTestChunk("EXIF", rotated)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeCanvasCropStill(tc.data, ".webp"); (got != nil) != tc.ready {
				t.Fatalf("unexpected crop decode: %v", got != nil)
			}
		})
	}
}

func TestVisibleCanvasCropJPEGProfileDoesNotReachPlatform(t *testing.T) {
	var raw bytes.Buffer
	size := image.Pt(32, 32)
	if err := jpeg.Encode(&raw, image.NewGray(image.Rectangle{Max: size}), nil); err != nil {
		t.Fatal(err)
	}
	encoded := raw.Bytes()
	const profile = "ICC_PROFILE\x00\x01\x01fixture"
	app2 := []byte{0xff, 0xe2, 0, byte(len(profile) + 2)}
	data := append(bytes.Clone(encoded[:2]), app2...)
	data = append(data, profile...)
	data = append(data, encoded[2:]...)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "profiled.jpg"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("profiled fixture: %d, %v", len(rows), err)
	}
	session, err := OpenPreviewSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer session.CloseError()
	crop := CanvasCrop{Rect: image.Rectangle{Max: size}, SourceSize: size, OutputSize: size}
	decoder := func(context.Context, []byte, CanvasCrop, int) (*image.RGBA, error) {
		t.Fatal("profiled JPEG reached the unprofiled acceleration path")
		return nil, nil
	}
	if got, err := session.LookupCanvasCropWithJPEGDecoder(t.Context(), PreviewRequest{ImageID: rows[0].ID}, crop, decoder); got.Image != nil || err == nil {
		t.Fatalf("profiled JPEG entered the visible unprofiled crop route: %+v, %v", got, err)
	}
}
