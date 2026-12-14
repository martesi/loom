package nativeui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestLightboxZoomAndCopyRetainFullStillDetailWithWarmPreview(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("disk preview requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		if os.Getenv("LOOM_TEST_COLD_PNG") == "1" {
			t.Fatalf("required FFmpeg is unavailable: %v", err)
		}
		t.Skip("FFmpeg is required to warm the real preview cache")
	}
	isolateConfigDir(t)
	dir := t.TempDir()
	input := filepath.Join(dir, "rulings.png")
	const width, height = 3200, 2200
	bounds := image.Rect(0, 0, width, height)
	pixels := image.NewRGBA(bounds)
	black, paper := color.RGBA{20, 20, 20, 255}, color.RGBA{224, 224, 224, 255}
	draw.Draw(pixels, pixels.Bounds(), &image.Uniform{C: paper}, image.Point{}, draw.Src)
	for x := 0; x < width; x += 6 {
		draw.Draw(pixels, image.Rect(x, 0, x+1, height), &image.Uniform{C: black}, image.Point{}, draw.Src)
	}
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, pixels), f.Close()); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("register patterned original: %+v, %v", images, err)
	}
	first := images[0]
	session, err := service.OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	warm, err := session.PrefetchLightboxRendition(t.Context(), service.PreviewRequest{ImageID: first.ID, Tier: previewTier},
		first.FilePath, first.SourceRevision, first.SourceFingerprint)
	<-session.Close()
	if err != nil || warm.Image == nil || warm.Image.Bounds() != image.Rect(0, 0, 640, 440) {
		t.Fatalf("neighbor prefetch did not warm a bounded 640px rendition: %v / %v", warm.Image != nil, err)
	}

	desktop := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	var copied []byte
	desktop.lightboxClipboard.writePNG = func(data []byte) error {
		copied = bytes.Clone(data)
		return nil
	}
	desktop.openRepository(repo.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	openFolderPreviewForID(t, desktop, dispatcher, tester, first.ID)
	s := desktop.lightbox
	if s == nil {
		t.Fatal("Lightbox did not open")
	}
	waitLightboxBitmap(t, s, dispatcher, tester)
	tester.Frame()
	if w, h := s.bitmap.Size(); w != width || h != height {
		t.Fatalf("Lightbox stretched a warm rendition: got %dx%d, want %dx%d", w, h, width, height)
	}
	for i := 0; i < 4 && s.camera.zoom < s.camera.maxZoom(); i++ {
		click("Zoom in")
	}
	stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
	if !ok || s.camera.zoom != s.camera.maxZoom() || s.camera.zoom <= 2 {
		t.Fatalf("full-detail fixture did not reach maximum zoom: %g", s.camera.zoom)
	}
	shot := tester.Image()
	y := int(stage.Bounds.Y + stage.Bounds.H/2)
	x := int(stage.Bounds.X + stage.Bounds.W/2)
	var rulings int
	for i := x - 120; i < x+120; i++ {
		if shot.RGBAAt(i, y).R > 150 && shot.RGBAAt(i+1, y).R < 75 {
			rulings++
		}
	}
	if rulings < 15 {
		t.Fatalf("zoom erased the thin vertical rulings: %d visible transitions, want at least 15", rulings)
	}

	desktop.runOnUI(func() { desktop.copyLightboxPreviewOnUI(desktop.lightbox) })
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.lightboxClipboard.pending }, tester.Frame, "full-detail clipboard PNG")
	got, err := png.Decode(bytes.NewReader(copied))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != bounds || color.RGBAModel.Convert(got.At(1500, 1100)) != black ||
		color.RGBAModel.Convert(got.At(1501, 1100)) != paper {
		t.Fatalf("clipboard lost original dimensions or ruling pixels: %v, %v, %v", got.Bounds(), got.At(1500, 1100), got.At(1501, 1100))
	}
}
