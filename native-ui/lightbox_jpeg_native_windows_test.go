package nativeui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestWindowsLightboxWICJPEGRendersEXIFOrientations(t *testing.T) {
	const width, height = 4200, 600
	bounds := image.Rect(0, 0, width, height)
	source := image.NewRGBA(bounds)
	colors := [4]color.RGBA{{R: 232, A: 255}, {G: 232, A: 255}, {B: 232, A: 255}, {R: 232, G: 232, A: 255}}
	for i, marker := range colors {
		x, y := (i%2)*(width/2), (i/2)*(height/2)
		draw.Draw(source, image.Rect(x, y, x+width/2, y+height/2), image.NewUniform(marker), image.Point{}, draw.Src)
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, source, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	decoder := lightboxPlatformJPEG()
	if decoder == nil {
		t.Fatal("Windows JPEG codec missing")
	}
	for i, corners := range [8][4]int{{0, 1, 2, 3}, {1, 0, 3, 2}, {3, 2, 1, 0}, {2, 3, 0, 1}, {0, 2, 1, 3}, {2, 0, 3, 1}, {3, 1, 2, 0}, {1, 3, 0, 2}} {
		orientation := i + 1
		got := decoder(t.Context(), encoded.Bytes(), width, height, orientation)
		want := bounds.Size()
		if orientation >= 5 {
			want.X, want.Y = want.Y, want.X
		}
		if got == nil || got.Bounds() != (image.Rectangle{Max: want}) {
			t.Fatalf("orientation %d did not decode original at %v", orientation, want)
		}
		for k, marker := range corners {
			x, y := want.X*(1+2*(k%2))/4, want.Y*(1+2*(k/2))/4
			got := color.RGBAModel.Convert(got.At(x, y)).(color.RGBA)
			target := colors[marker]
			if absInt(int(got.R)-int(target.R)) > 12 || absInt(int(got.G)-int(target.G)) > 12 ||
				absInt(int(got.B)-int(target.B)) > 12 || got.A != 255 {
				t.Fatalf("orientation %d corner %d = %v, want %v", orientation, k, got, target)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if decoder(ctx, encoded.Bytes(), width, height, 1) != nil || decoder(t.Context(), encoded.Bytes(), width-1, height, 1) != nil {
		t.Fatal("canceled or dimension-mismatched source was accepted")
	}
}

func TestWindowsLightboxWICOpensOriginalOnEntry(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	isolateConfigDir(t)
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "original.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	bounds := image.Rect(0, 0, 6000, 4000)
	if err := errors.Join(jpeg.Encode(f, image.NewGray(bounds), nil), f.Close()); err != nil {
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
		t.Fatalf("scan: %v / %d", err, len(rows))
	}
	desktop := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	var shown image.Image
	desktop.lightboxPreview = newDesktopPreviewWithPresentation(desktop, func(identity previewIdentity, result service.PreviewResult, err error, kind previewViewKind) {
		desktop.applyLightboxPreviewOnUI(identity, result, err, kind)
		shown = result.Image
	}, false)
	tester := ui.NewTester(desktop.View, 1200, 800)
	desktop.openRepository(repo.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	open := func() image.Image {
		t.Helper()
		openFolderPreviewForID(t, desktop, dispatcher, tester, rows[0].ID)
		state := desktop.lightbox
		if state == nil {
			t.Fatal("Lightbox did not open")
		}
		waitLightboxBitmap(t, state, dispatcher, tester)
		tester.Frame()
		if w, h := state.bitmap.Size(); w != bounds.Dx() || h != bounds.Dy() || state.camera.zoom != 1 {
			t.Fatalf("Lightbox opened at %dx%d, zoom %g; want original at fit", w, h, state.camera.zoom)
		}
		return shown
	}
	first := open()
	tester.Key(0, ui.KeyEscape)
	tester.Advance(80 * time.Millisecond)
	tester.Frame()
	if desktop.lightbox != nil {
		t.Fatal("Escape did not close the Lightbox")
	}
	if got := open(); got == nil || got != first {
		t.Fatal("immediate reopen did not reuse the verified WIC buffer")
	}
}

func TestWindowsLightboxWICReadsVerifiedLinkedOriginal(t *testing.T) {
	const width, height = 3900, 3400
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	// APP1, TIFF IFD0 Orientation=6 (quarter turn).
	exif := []byte{0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	data := bytes.Join([][]byte{encoded.Bytes()[:2], exif, encoded.Bytes()[2:]}, nil)
	target := filepath.Join(t.TempDir(), "original.jpg")
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if err := os.Symlink(target, filepath.Join(repo.Path, "linked.jpg")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 {
		t.Fatalf("scan: %v / %d", err, len(rows))
	}
	session, err := service.OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.CloseError()
	decode := lightboxPlatformJPEG()
	if decode == nil {
		t.Fatal("Windows JPEG codec missing")
	}
	row := rows[0]
	var decoded image.Image
	var nativeTime time.Duration
	start := time.Now()
	got, err := session.LookupLightboxRenditionWithDecoder(t.Context(), service.PreviewRequest{ImageID: row.ID, Tier: 640},
		row.FilePath, row.SourceRevision, row.SourceFingerprint, func(ctx context.Context, data []byte, w, h, orientation int) image.Image {
			if orientation != 6 || w != width || h != height {
				t.Errorf("WIC request: %dx%d, orientation %d", w, h, orientation)
			}
			nativeStarted := time.Now()
			decoded = decode(ctx, data, w, h, orientation)
			nativeTime = time.Since(nativeStarted)
			return decoded
		})
	t.Logf("verified linked EXIF-6 WIC: codec %s, lookup %s", nativeTime, time.Since(start))
	if err != nil || decoded == nil || got.Image != decoded || got.Outcome != service.PreviewReady || !got.ViewOnly ||
		decoded.Bounds() != image.Rect(0, 0, height, width) {
		t.Fatalf("verified linked original did not use WIC output: codec=%s result=%+v / %v", nativeTime, got, err)
	}
}
