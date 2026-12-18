package nativeui

import (
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeLightboxPlaysSelectedGIFAndStopsOnNavigation(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("confined native previews require Linux or Windows")
	}
	isolateConfigDir(t)
	const name = "animation.gif"
	root := t.TempDir()
	red, blue := color.RGBA{R: 230, A: 255}, color.RGBA{B: 200, A: 255}
	bounds := image.Rect(0, 0, 800, 400)
	palette := color.Palette{red, blue}
	first, second := image.NewPaletted(bounds, palette), image.NewPaletted(bounds, palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	const finite = "z-finite.gif"
	for _, fixture := range []struct {
		name  string
		loops int
	}{{name, 0}, {finite, -1}} {
		f, err := os.Create(filepath.Join(root, fixture.name))
		if err != nil {
			t.Fatal(err)
		}
		err = gif.EncodeAll(f, &gif.GIF{
			Image: []*image.Paletted{first, second}, Delay: []int{25, 25}, LoopCount: fixture.loops,
			Config: image.Config{Width: 800, Height: 400, ColorModel: palette},
		})
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatalf("write GIF: %v / %v", err, closeErr)
		}
	}
	writeColdFixturePNG(t, filepath.Join(root, "static.png"))
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Assets orders these slides by creation date; keep it identical to
	// the legacy folder's filename order, regardless of scan concurrency.
	for i, name := range []string{name, "static.png", finite} {
		result, err := repo.DB.Exec("UPDATE images SET created_at = ? WHERE file_path = ?", time.Date(2025, 1, 3-i, 0, 0, 0, 0, time.UTC).Format(time.RFC3339), filepath.Join(repo.Path, name))
		if err != nil {
			t.Fatal(err)
		}
		if changed, err := result.RowsAffected(); err != nil || changed != 1 {
			t.Fatalf("set slide order for %s: updated %d rows, error %v", name, changed, err)
		}
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // Playback must not start FFmpeg.
	d := NewDesktop(nil)
	dispatch := newQueuedDispatcher()
	d.attachDispatcher(dispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, d) })
	d.openRepository(repo.Path)
	awaitDesktopLoad(t, d, dispatch)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	tester.Frame()
	id := rowForName(d.workspace.Assets, name).ID
	openFolderPreviewForID(t, d, dispatch, tester, id)
	awaitRepositoryPhase(t, dispatch, func() bool {
		return d.lightbox == nil || d.lightbox.bitmap == nil
	}, tester.Frame, "animated GIF Lightbox")
	if w, h := d.lightbox.bitmap.Size(); w != 800 || h != 400 {
		t.Fatalf("GIF preview is %d×%d instead of the original 800×400", w, h)
	}

	assertPixel := func(want color.RGBA) {
		t.Helper()
		tester.Frame()
		if got := tester.Image().RGBAAt(600, 400); got != want {
			t.Fatalf("Lightbox painted %v, want %v", got, want)
		}
	}
	assertPixel(red)
	tester.Advance(350 * time.Millisecond)
	assertPixel(blue)
	tester.Advance(200 * time.Millisecond)
	assertPixel(red)

	tester.Key(0, ui.KeyRight)
	tester.Frame()
	still := rowForName(d.workspace.Assets, "static.png").ID
	awaitRepositoryPhase(t, dispatch, func() bool {
		return d.lightbox == nil || d.lightbox.bitmap == nil || d.lightbox.position.id != still
	}, tester.Frame, "static slide after GIF")
	tester.Advance(500 * time.Millisecond)
	assertPixel(color.RGBA{G: 245, A: 255})
	if d.lightbox.animation.frames != nil {
		t.Fatal("leaving the GIF retained its animation")
	}
	finiteID := rowForName(d.workspace.Assets, finite).ID
	tester.Key(0, ui.KeyRight)
	tester.Frame()
	awaitRepositoryPhase(t, dispatch, func() bool {
		return d.lightbox == nil || d.lightbox.bitmap == nil || d.lightbox.position.id != finiteID
	}, tester.Frame, "one-loop GIF")
	assertPixel(red)
	tester.Advance(850 * time.Millisecond)
	assertPixel(blue)
	tester.Advance(250 * time.Millisecond)
	assertPixel(blue)

	tester.Key(0, ui.KeyRight)
	tester.Frame()
	awaitRepositoryPhase(t, dispatch, func() bool {
		return d.lightbox == nil || d.lightbox.bitmap == nil || d.lightbox.position.id != id
	}, tester.Frame, "restart of GIF slide")
	assertPixel(red)
	tester.Key(0, ui.KeyEscape)
	tester.Advance(500 * time.Millisecond)
	tester.Frame()
	if d.lightbox != nil {
		t.Fatal("closed Lightbox retained a GIF slide")
	}
}
