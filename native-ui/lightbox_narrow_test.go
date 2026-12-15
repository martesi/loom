package nativeui

import (
	"image/color"
	"math"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func TestLightboxControlsFitNarrowWindow(t *testing.T) {
	for _, width := range []int{680, 900, 1200} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			isolateConfigDir(t)
			path, first, second, outside := lightboxFixture(t, false)
			seedLightboxRelatedPoster(t, path, outside)
			t.Setenv("PATH", t.TempDir())
			const prompt = "Blue ink linework on paper with a series of fine, alternating strokes across the composition."
			repo, err := store.Bootstrap(path)
			if err != nil {
				t.Fatal(err)
			}
			promptID, err := repo.FindOrCreatePrompt("Blue linework", prompt, "")
			if err != nil {
				repo.Close()
				t.Fatal(err)
			}
			if err := repo.SetImagePrompt(outside.ID, &promptID); err != nil {
				repo.Close()
				t.Fatal(err)
			}
			if err := repo.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := repoapp.New(nil).Open(path); err != nil {
				t.Fatal(err)
			}
			desktop := NewDesktop(nil)
			if width == 680 {
				desktop.appearance.values.Theme = "dark"
			} else {
				desktop.appearance.values.Theme = "light"
			}
			dispatcher := newQueuedDispatcher()
			desktop.attachDispatcher(dispatcher)
			t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			height := float32(480)
			if width == 1200 {
				height = 800
			}
			tester := ui.NewTester(desktop.View, float32(width), height)
			if err := tester.Click(filepath.Base(path)); err != nil {
				t.Fatal(err)
			}
			awaitDesktopWorkspace(t, desktop, dispatcher)
			tester.Frame()
			openFolderPreviewForID(t, desktop, dispatcher, tester, first.ID)
			if desktop.lightbox == nil || desktop.lightbox.position.id != first.ID || desktop.page != canvasPage {
				t.Fatal("Folders did not open the selected file over Canvas")
			}

			buttonBounds := func(label string) ui.Rect {
				t.Helper()
				dialog, found := tester.AccessByRole(ui.RoleDialog, "Image preview")
				if !found {
					t.Fatal("preview dialog is missing")
				}
				button, found := tester.AccessByRole(ui.RoleButton, label)
				if !found {
					button, found = tester.AccessByRole(ui.RoleToggleButton, label)
				}
				if !found {
					t.Fatalf("preview control %q is missing", label)
				}
				b, d := button.Bounds, dialog.Bounds
				if b.W <= 0 || b.H <= 0 || b.X < d.X || b.Y < d.Y || b.X+b.W > d.X+d.W || b.Y+b.H > d.Y+d.H {
					t.Fatalf("preview control %q is clipped: control=%+v dialog=%+v", label, b, d)
				}
				return b
			}
			click := func(label string) {
				t.Helper()
				b := buttonBounds(label)
				tester.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
				tester.Frame()
			}
			for _, label := range []string{
				"Close preview", "Previous image", "Next image", "Zoom out", "Zoom in",
				"Show info panel", "Back", "Forward", "Reveal in File Manager", "Copy file path",
			} {
				buttonBounds(label)
			}

			assertStage := func(w int) {
				t.Helper()
				stage, ok := tester.AccessByRole(ui.RoleRegion, "Preview image")
				if !ok || stage.Bounds != (ui.Rect{W: float32(w), H: height}) {
					t.Fatalf("preview does not reach the viewport edges: %+v", stage.Bounds)
				}
				if p := tester.Image().RGBAAt(1, 1); p != (color.RGBA{17, 17, 17, 255}) {
					t.Fatalf("preview background changed with the app theme or exposed the workspace: %v", p)
				}
			}
			assertStage(width)

			s := desktop.lightbox
			click("Next image")
			if s.position.id != second.ID {
				t.Fatal("Next did not open the second image")
			}
			click("Previous image")
			if s.position.id != first.ID {
				t.Fatal("Previous did not return to the first image")
			}
			if cachedPreviewFixtureSupported() {
				waitLightboxBitmap(t, s, dispatcher, tester)
				click("Zoom in")
				if s.camera.zoom <= 1 {
					t.Fatal("Zoom in did not change the image scale")
				}
				click("Zoom out")
				if s.camera.zoom != 1 {
					t.Fatal("Zoom out did not restore fit")
				}
				click("Zoom in")
				click("Next image")
				if s.position.id != second.ID || s.camera.zoom != 1 {
					t.Fatal("Next did not advance and reset zoom from a zoomed image")
				}
			}
			click("Show info panel")
			rail := 272
			if width == 680 {
				rail = 248
			}
			if info, found := tester.AccessByRole(ui.RoleRegion, "Image info"); !found ||
				info.Bounds.X != float32(width-rail) || info.Bounds.W != float32(rail) || info.Bounds.H != height {
				t.Fatalf("info panel does not occupy the full-height responsive rail: %+v", info.Bounds)
			}
			assertStage(width - rail)
			toggle, found := tester.AccessByRole(ui.RoleToggleButton, "Hide info panel")
			if !found || !toggle.Checked || !tester.HasText("No prompt attached") || !tester.HasText("—") ||
				tester.HasText("Derived from · 1") || tester.HasText("Derived images · 1") {
				t.Fatalf("empty info states or checked toggle differ from the original: %q", tester.Texts())
			}
			toolbar, found := tester.AccessByRole(ui.RoleToolbar, "Preview actions")
			close := buttonBounds("Close preview")
			if !found || toolbar.Bounds.X < close.X+close.W || toolbar.Bounds.X+toolbar.Bounds.W > float32(width-rail) {
				t.Fatalf("info-open toolbar covers Close or the rail: %+v, close %+v", toolbar.Bounds, close)
			}
			click("Previous image")
			showRelatedForTest(t, tester)
			tile := buttonBounds(filepath.Base(outside.FilePath))
			if math.Abs(float64(tile.W)-64) > 1e-3 || math.Abs(float64(tile.H)-64) > 1e-3 || !tester.HasText("Derived images · 1") {
				t.Fatalf("related asset is not a labeled 64px thumbnail tile: %+v", tile)
			}
			if cachedPreviewFixtureSupported() {
				awaitLightboxRelatedPoster(t, desktop, dispatcher, tester, canvasPosterKey{id: outside.ID})
				pixel := tester.Image().RGBAAt(int(tile.X+tile.W/2), int(tile.Y+tile.H/2))
				if pixel.B < 150 || pixel.R > 50 || pixel.G > 50 {
					t.Fatalf("related tile did not paint blue original pixels: %v", pixel)
				}
			}
			pointerOutside := ui.Point{X: 2, Y: 2}
			tester.MoveTo(pointerOutside)
			pixelX, pixelY := int(tile.X), int(tile.Y+tile.H/2)
			unhovered := tester.Image().RGBAAt(pixelX, pixelY)
			tester.MoveTo(tile.Center())
			if hovered := tester.Image().RGBAAt(pixelX, pixelY); hovered == unhovered {
				t.Errorf("hover did not show the related thumbnail border: %v", hovered)
			}
			if current := buttonBounds(filepath.Base(outside.FilePath)); current != tile {
				t.Errorf("hover moved the related thumbnail: %v -> %v", tile, current)
			}
			click(filepath.Base(outside.FilePath))
			tester.MoveTo(pointerOutside)
			source := buttonBounds(filepath.Base(first.FilePath))
			hint, found := tester.Find("Jump in Preview →")
			if !found {
				t.Fatal("related source label not found")
			}
			tester.MoveTo(source.Center())
			if current, found := tester.Find("Jump in Preview →"); !found || current != hint {
				t.Errorf("hover moved the related source content: %v -> %v", hint, current)
			}
			if err := tester.Click("Details"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if s.position.id != outside.ID || !tester.HasText(prompt) || tester.HasText("No prompt attached") {
				t.Fatalf("thumbnail did not open the related image and its saved prompt: %q", tester.Texts())
			}
			if width == 680 {
				click("Close preview")
			} else {
				tester.MoveTo(ui.Point{X: close.X + close.W/2, Y: close.Y + close.H/2})
				tester.Advance(time.Second)
				if _, shown := tester.AccessByRole(ui.RoleTooltip, "Close preview  Escape"); !shown {
					t.Fatalf("hover hint is missing: %q", tester.Texts())
				}
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
			}
			if desktop.lightbox != nil {
				t.Fatal("Close did not dismiss the preview")
			}
		})
	}
}
