package nativeui

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/store"
)

func TestNativeSettingsCacheInvalidationMatchesPlatformSupport(t *testing.T) {
	d := &Desktop{}
	if available := d.settingsActionsOnUI().OnInvalidateCache != nil; available != cachedPreviewFixtureSupported() {
		t.Fatalf("cache invalidation available = %t on this platform", available)
	}
}

func TestNativeSettingsCacheInvalidationFailureUsesUnifiedNotice(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("cache invalidation is unavailable on this platform")
	}
	workspace, _ := loadPaletteWorkspace(t, "Cache invalidation failure", []paletteWorkspaceAsset{{name: "image.png"}})
	d := &Desktop{workspace: workspace, page: assetsPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, 1200, 800)
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, d, tester, dispatcher)
	clickNativeBatchTrashControl(t, tester, "Repository")
	scrollRepositoryActions(t, tester)
	cache := filepath.Join(workspace.Repository.Path, ".loom", "thumbs")
	if _, err := os.Stat(cache); err == nil {
		if err := os.Rename(cache, cache+"-fixture-original"); err != nil {
			t.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, []byte("not a cache directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	clickNativeBatchTrashControl(t, tester, "Invalidate cache")
	clickNativeBatchTrashControl(t, tester, "Invalidate cache")
	awaitPaletteRescan(t, d, tester, dispatcher)
	assertUnifiedActionFailure(t, d, tester, "Couldn’t invalidate the preview cache", "The current workspace remains open. Try again.")
	if d.settingsSnapshot.Feedback != "" || !d.settingsOpen || d.workspace != workspace || d.cacheInvalidating {
		t.Fatal("failed cache invalidation replaced the workspace, kept work pending, or duplicated the error")
	}
	clickNativeBatchTrashControl(t, tester, "Dismiss notification")
	if d.revealNotice.Peek().visible() || !d.settingsOpen {
		t.Fatal("dismissal did not leave Settings open")
	}
}

func TestNativeSettingsCacheCancelReturnsFocusToOpener(t *testing.T) {
	if !cachedPreviewFixtureSupported() {
		t.Skip("cache invalidation is unavailable on this platform")
	}
	for _, layout := range []struct {
		name string
		w, h int
	}{{"narrow", 680, 480}, {"wide", 1200, 800}} {
		t.Run(layout.name, func(t *testing.T) {
			workspace, _ := loadPaletteWorkspace(t, "Cache confirmation focus", []paletteWorkspaceAsset{{name: "image.png"}})
			d := NewDesktop(nil)
			dispatcher := attachPaletteTestDispatcher(t, d)
			d.openRepository(workspace.Repository.Path)
			awaitDesktopLoad(t, d, dispatcher)
			tester := ui.NewTester(d.View, float32(layout.w), float32(layout.h))
			tester.Key(ui.Cmd, ui.KeyComma)
			tester.Frame()
			awaitSettingsLoad(t, d, tester, dispatcher)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}

			click("Repository")
			scrollRepositoryActions(t, tester)
			click("Invalidate cache")
			request := d.paletteRescanRequest
			for _, dismiss := range []string{"Escape", "Cancel"} {
				if !tester.Focused("Cancel") {
					t.Fatalf("%s: confirmation did not focus Cancel", dismiss)
				}
				if dismiss == "Escape" {
					tester.Key(0, ui.KeyEscape)
					tester.Frame()
				} else {
					click("Cancel")
				}
				if !d.settingsOpen || d.settingsState.ConfirmCacheInvalidation || !tester.Focused("Invalidate cache") {
					t.Fatalf("%s did not restore the cache opener in Settings", dismiss)
				}
				tester.Key(0, ui.KeyEnter)
				tester.Frame()
				if !d.settingsOpen || !d.settingsState.ConfirmCacheInvalidation || d.cacheInvalidating || d.paletteRescanRequest != request {
					t.Fatalf("Enter after %s did not reopen only the confirmation", dismiss)
				}
			}
		})
	}
}

func TestSettingsCacheCancelSkipsUnavailableOpener(t *testing.T) {
	for _, unavailable := range []string{"unmounted", "disabled"} {
		t.Run(unavailable, func(t *testing.T) {
			initial := SettingsSnapshot{Theme: "system", RepositoryOpen: true}
			data := ui.NewSignal(&initial)
			state := &SettingsViewState{}
			invalidations := 0
			view := settingsViewWithSnapshot(data.Get, SettingsActions{OnInvalidateCache: func() { invalidations++ }}, state)
			settingsOpen := ui.NewSignal(true)
			tester := ui.NewTester(func() {
				ui.DialogBase(settingsOpen, func(_, panel ui.Element) {
					panel.Style(s.Width(700), s.Height(760)).Children(func() {
						ui.Button("Settings home")
						view()
					})
				})
			}, float32(1200), float32(800))
			for _, label := range []string{"Repository", "Invalidate cache"} {
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			updated := initial
			if unavailable == "unmounted" {
				updated.RepositoryOpen = false
			} else {
				updated.BusyOperation = "rescan"
			}
			data.Set(&updated)
			tester.Frame()
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if !settingsOpen.Peek() || state.ConfirmCacheInvalidation || tester.Focused("Invalidate cache") {
				t.Fatalf("cancel focused an unavailable opener (%s)", unavailable)
			}
			data.Set(&initial)
			tester.Frame()
			if tester.Focused("Invalidate cache") || invalidations != 0 {
				t.Fatalf("cancel left a pending request after %s: focus=%t invalidations=%d", unavailable, tester.Focused("Invalidate cache"), invalidations)
			}
		})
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
	tester := ui.NewTester(d.View, float32(1200), float32(800))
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
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, d, tester, dispatch)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}

	click("Repository")
	scrollRepositoryActions(t, tester)
	click("Invalidate cache")
	click("Cancel")
	for file, want := range map[string][]byte{cache: corrupt, source: original} {
		if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("cancel changed %s: %v", filepath.Base(file), err)
		}
	}

	writeColdFixturePNG(t, filepath.Join(path, "not-registered.png"))
	click("Invalidate cache")
	click("Invalidate cache")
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
