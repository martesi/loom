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

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeColdRenditionShowsJPEGInAssetsAndLightboxWithoutFFmpeg(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined native previews require Linux or Windows")
	}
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
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	tester.Frame()

	row := rowForName(d.workspace.Assets, name)
	t.Setenv("PATH", t.TempDir())
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		t.Fatal("the fixture must exclude external FFmpeg")
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	awaitCanvasPosters(t, d, dispatch, tester, 1, 1)
	card, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(row.ID, name))
	if !ok {
		t.Fatal("mounted Assets drawer did not show the JPEG row")
	}
	well := ui.Rect{X: card.Bounds.X + 8, Y: card.Bounds.Y + (card.Bounds.H-36)/2, W: 50, H: 36}
	if !canvasPosterHasFixturePixels(tester.Image(), well) {
		t.Fatal("Assets did not paint the cold JPEG without FFmpeg")
	}
	cache, err := service.SystemPreviewCachePath(path)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(filepath.Join(cache, "thumbs")); err != nil || len(entries) != 1 ||
		filepath.Ext(entries[0].Name()) != ".webp" {
		t.Fatalf("Assets did not persist its WebP preview: %v / %v", entries, err)
	}

	tester.Resize(float32(1024), float32(720))
	tester.Frame()
	openFolderPreviewForID(t, d, dispatch, tester, row.ID)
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
