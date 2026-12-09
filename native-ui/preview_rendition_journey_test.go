package nativeui

import (
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeColdRenditionShowsJPEGInAssetsAndLightbox(t *testing.T) {
	report := requireColdPNGEncoder(t)
	isolateConfigDir(t)
	const name = "cold-rendition.jpg"
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := repo.Path
	src := image.NewRGBA(image.Rect(0, 0, 800, 400))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{G: 245, A: 255}), image.Point{}, draw.Src)
	f, err := os.Create(filepath.Join(path, name))
	if err != nil {
		t.Fatal(err)
	}
	if err, closeErr := jpeg.Encode(f, src, nil), f.Close(); err != nil || closeErr != nil {
		t.Fatalf("write fixture: %v / %v", err, closeErr)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatch := newQueuedDispatcher()
	d.attachDispatcher(dispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	d.openRepository(path)
	awaitDesktopLoad(t, d, dispatch)
	tester := ui.NewTester(d.View, 1200, 800)
	tester.Frame()

	row := rowForName(d.workspace.Assets, name)
	encoderPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		t.Fatal("FFmpeg is still available in the failed-encoder phase")
	}
	clickAssetListItem(t, tester, d, row.ID, name)
	waitDesktopPreview(t, d, dispatch, tester, previewViewFailed)
	if !tester.HasText("The preview could not be opened.") {
		t.Fatal("missing encoder did not settle the loading state")
	}

	t.Setenv("PATH", encoderPath)
	for _, label := range []string{"Canvas", "Assets"} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	waitDesktopPreview(t, d, dispatch, tester, previewViewReady)
	assertColdPNGVisible(t, d, tester, row.ID, name, path, report)

	if err := tester.Click("Open image preview"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	awaitRepositoryPhase(t, dispatch, func() bool {
		return d.lightbox == nil || d.lightbox.bitmap == nil
	}, tester.Frame, "cold JPEG Lightbox")
	if w, h := d.lightbox.bitmap.Size(); d.lightbox.position.id != row.ID || w != 800 || h != 400 {
		t.Fatalf("Lightbox did not show the selected JPEG at its original 800×400 size: %d×%d", w, h)
	}
	bounds := tester.Image().Bounds()
	if !canvasPosterHasFixturePixels(tester.Image(), ui.Rect{X: float32(bounds.Dx())/2 - 20, Y: float32(bounds.Dy())/2 - 20, W: 40, H: 40}) {
		t.Fatal("Lightbox did not paint the cold JPEG")
	}
}
