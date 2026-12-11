package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeSettingsCacheInvalidationMatchesPlatformSupport(t *testing.T) {
	d := &Desktop{}
	if available := d.settingsActionsOnUI().OnInvalidateCache != nil; available != cachedPreviewFixtureSupported() {
		t.Fatalf("cache invalidation available = %t on this platform", available)
	}
}

func TestNativeSettingsInvalidatesCorruptPreview(t *testing.T) {
	requireColdPNGEncoder(t)
	isolateConfigDir(t)
	const name = "recovery.png"
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := repo.Path
	source := filepath.Join(path, name)
	writeColdFixturePNG(t, source)
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("register fixture: %d assets, %v", len(images), err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	cache := seedPreviewCache(t, path, images[0], 320)
	corrupt := []byte("invalid generated WebP")
	if err := os.WriteFile(cache, corrupt, 0o600); err != nil {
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
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	label := assetListItemLabel(images[0].ID, name)
	rowHasPixels := func() bool {
		t.Helper()
		card := requirePageButton(t, tester, d, canvasPage, label)
		well := ui.Rect{X: card.Bounds.X + 8, Y: card.Bounds.Y + (card.Bounds.H-36)/2, W: 50, H: 36}
		return canvasPosterHasFixturePixels(tester.Image(), well)
	}
	awaitCanvasPosters(t, d, dispatch, tester, 0, 1)
	if rowHasPixels() {
		t.Fatal("corrupt cached poster unexpectedly painted the fixture")
	}
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, d, tester, dispatch)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}

	click("Repository")
	click("Invalidate cache")
	click("Cancel")
	for file, want := range map[string][]byte{cache: corrupt, source: original} {
		if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("cancel changed %s: %v", filepath.Base(file), err)
		}
	}

	writeColdFixturePNG(t, filepath.Join(path, "not-registered.png"))
	click("Invalidate cache")
	click("Confirm invalidation")
	awaitPaletteRescan(t, d, tester, dispatch)
	if !tester.HasText("Generated preview files removed: 1.") {
		t.Fatalf("missing generated-preview removal feedback: %q", tester.Texts())
	}
	if len(d.workspace.Assets) != 1 {
		t.Fatalf("cache invalidation unexpectedly discovered sources: %d assets", len(d.workspace.Assets))
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("corrupt cache still present: %v", err)
	}
	if got, err := os.ReadFile(source); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("invalidation changed the source: %v", err)
	}
	click("Close settings")
	awaitCanvasPosters(t, d, dispatch, tester, 1, 1)
	if !rowHasPixels() {
		t.Fatal("selected asset did not paint the regenerated preview")
	}
	openFolderPreviewForID(t, d, dispatch, tester, images[0].ID)
	awaitRepositoryPhase(t, dispatch, func() bool {
		return d.lightbox == nil || d.lightbox.bitmap == nil
	}, tester.Frame, "regenerated Lightbox preview")
	bounds := tester.Image().Bounds()
	if !canvasPosterHasFixturePixels(tester.Image(), ui.Rect{X: float32(bounds.Dx())/2 - 20, Y: float32(bounds.Dy())/2 - 20, W: 40, H: 40}) {
		t.Fatal("Lightbox did not paint the regenerated preview")
	}
}
