package nativeui

import (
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

func TestLightboxSelected16BitPNGKeepsDetailColdAndWarm(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("disk preview requires Linux or Windows")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		if os.Getenv("LOOM_TEST_COLD_PNG") == "1" {
			t.Fatal(err)
		}
		t.Skip("FFmpeg is required to warm the real preview cache")
	}
	isolateConfigDir(t)
	const width, height = 1600, 960
	bounds := image.Rect(0, 0, width, height)
	writePNG := func(path string, pixels draw.Image) {
		t.Helper()
		draw.Draw(pixels, bounds, &image.Uniform{C: color.Gray16{Y: 0xe000}}, image.Point{}, draw.Src)
		for x := 0; x < width; x += 6 {
			draw.Draw(pixels, image.Rect(x, 0, x+1, height), &image.Uniform{C: color.Gray16{Y: 0x1400}}, image.Point{}, draw.Src)
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(png.Encode(file, pixels), file.Close()); err != nil {
			t.Fatal(err)
		}
	}

	dir := t.TempDir()
	writePNG(filepath.Join(dir, "01-16-bit.png"), image.NewGray16(bounds))
	writePNG(filepath.Join(dir, "02-control.png"), image.NewGray(bounds))
	repo, err := store.Bootstrap(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 2 {
		t.Fatalf("registered images: %+v, %v", images, err)
	}
	first, second := images[0], images[1]
	if filepath.Base(first.FilePath) != "01-16-bit.png" {
		first, second = second, first
	}
	check := func(t *testing.T) {
		desktop := NewDesktop(nil)
		dispatcher := attachPaletteTestDispatcher(t, desktop)
		tester := ui.NewTester(desktop.View, float32(1200), float32(800))
		desktop.openRepository(repo.Path)
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
		openFolderPreviewForID(t, desktop, dispatcher, tester, first.ID)
		s := desktop.lightbox
		if s == nil {
			t.Fatal("Lightbox did not open")
		}
		checkFull := func(id int64) {
			t.Helper()
			waitLightboxBitmap(t, s, dispatcher, tester)
			tester.Frame()
			if w, h := s.bitmap.Size(); s.position.id != id || w != width || h != height {
				t.Fatalf("selected slide %d: bitmap %dx%d, want slide %d at %dx%d", s.position.id, w, h, id, width, height)
			}
		}
		checkFull(first.ID)
		if err := tester.Click("Zoom in"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
		if !ok {
			t.Fatal("missing Lightbox stage")
		}
		shot := tester.Image()
		x, y := int(stage.Bounds.X+stage.Bounds.W/2), int(stage.Bounds.Y+stage.Bounds.H/2)
		transitions := 0
		for i := x - 120; i < x+120; i++ {
			if shot.RGBAAt(i, y).R > 150 && shot.RGBAAt(i+1, y).R < 75 {
				transitions++
			}
		}
		if transitions < 12 {
			t.Fatalf("zoom erased thin rulings: got %d visible transitions", transitions)
		}
		if err := tester.Click("Next image"); err != nil {
			t.Fatal(err)
		}
		checkFull(second.ID)
		if err := tester.Click("Previous image"); err != nil {
			t.Fatal(err)
		}
		checkFull(first.ID)
	}
	t.Run("cold", check)
	session, err := service.OpenPreviewSession(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	warm, err := session.PrefetchLightboxRendition(t.Context(), service.PreviewRequest{ImageID: first.ID, Tier: previewTier},
		first.FilePath, first.SourceRevision, first.SourceFingerprint)
	<-session.Close()
	if err != nil || warm.Image == nil || warm.Image.Bounds().Dx() != previewTier {
		t.Fatalf("warm fixture did not supply the low-resolution control: %+v, %v", warm, err)
	}
	t.Run("warm", check)
}
