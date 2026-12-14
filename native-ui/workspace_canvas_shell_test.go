package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type shellFixturePicker string

func (path shellFixturePicker) PickDirectory(context.Context, string) (string, error) {
	return string(path), nil
}

func TestNativeCanvasFirstWorkspaceShell(t *testing.T) {
	for _, size := range []struct{ w, h int }{{1200, 800}, {680, 480}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			fixture := seedNativeModeFixture(t, "Reference board")
			if err := (&service.ImageService{}).SetViewport(fixture.path, service.Viewport{Zoom: 1, X: 38, Y: 135}); err != nil {
				t.Fatal(err)
			}
			desktop := NewDesktop(shellFixturePicker(fixture.path))
			dispatcher := newQueuedDispatcher()
			desktop.attachDispatcher(dispatcher)
			t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			tester := ui.NewTester(desktop.View, float32(size.w), float32(size.h))
			click := func(label string) {
				t.Helper()
				if button, found := tester.AccessByRole(ui.RoleToggleButton, label); found {
					bounds := button.Bounds
					tester.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
				} else if err := tester.Click(label); err != nil {
					t.Fatalf("click %s: %v", label, err)
				}
				tester.Frame()
			}
			click("Open Folder")
			awaitDesktopLoad(t, desktop, dispatcher)
			tester.Frame()
			if id := fixture.ids["a.png"]; id == 0 {
				t.Fatal("missing linked fixture card")
			} else if _, found := tester.AccessNamed(fmt.Sprintf("a.png · %d", id)); !found {
				t.Fatal("the first Canvas frame needs another user action before projecting its placed cards")
			}
			tester.Frame()
			if desktop.page != canvasPage {
				t.Fatalf("repository opened page %v, want Canvas", desktop.page)
			}
			wantBounds := ui.Rect{W: float32(size.w), H: float32(size.h)}
			assertBounds := func() {
				t.Helper()
				if got := committedCanvasBounds(t, tester); got != wantBounds {
					t.Fatalf("canvas does not fill the workspace: %+v, want %+v", got, wantBounds)
				}
			}
			assertBounds()
			for _, area := range []struct {
				name   string
				inset  float32
				bottom bool
			}{
				{"Canvas workspace controls", 12, false}, {"Canvas Actions", 12, true},
			} {
				node, found := tester.AccessByRole(ui.RoleToolbar, area.name)
				b := node.Bounds
				inset := b.Y
				if area.bottom {
					inset = float32(size.h) - (b.Y + b.H)
				}
				wantX := b.X + b.W/2
				if area.bottom {
					wantX = b.X + 34
				}
				if !found || math.Abs(float64(wantX-wantBounds.W/2)) > 1 || inset != area.inset {
					t.Fatalf("%s does not float at reference position: %+v found=%v", area.name, b, found)
				}
			}
			for _, label := range []string{"Recent", "Canvas", "Assets shelf", "←", "→", "↑", "↓", "−", "+", "Undo", "Redo"} {
				if _, found := tester.AccessByRole(ui.RoleButton, label); found {
					t.Errorf("non-Wails button %q exists in the Canvas shell", label)
				}
			}
			for _, label := range []string{"Switch repository", "View", "Edit", "Show commands", "Assets", "Inspector", "Repository actions", "Fit View", "Camera options"} {
				if state, found := tester.AccessNamed(label); !found || state.Bounds.X < 0 || state.Bounds.X+state.Bounds.W > wantBounds.W {
					t.Errorf("reference button %q absent or clipped: %+v found=%v", label, state, found)
				}
			}
			if _, shown := tester.AccessNamed("Auto Layout"); shown {
				t.Fatal("View's dock exposes Auto Layout")
			}
			click("Assets")
			if _, found := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !found {
				t.Fatal("Assets control did not open the drawer over Canvas")
			}
			assertBounds()
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if _, found := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); found {
				t.Fatal("Escape did not close temporary Assets")
			}
			assertBounds()
			activeMode, found := tester.AccessByRole(ui.RoleToggleButton, "View")
			if !found || !activeMode.Checked {
				t.Fatal("reference View toggle is not selected")
			}
			x, y := int(activeMode.Bounds.X+7), int(activeMode.Bounds.Y+8)
			modeColor := tester.Image().At(x, y)
			click("Inspector")
			if _, found := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); !found {
				t.Fatal("Inspector did not open as an overlay with no Canvas selection")
			}
			if got := tester.Image().At(x, y); got != modeColor {
				t.Fatalf("Inspector painted over the floating toolbar: got %v, want %v", got, modeColor)
			}
			assertBounds()
			click("Inspector")
			if _, found := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); found {
				t.Fatal("Inspector toggle left its overlay open")
			}
			assertBounds()
			click("Show commands")
			if !desktop.palette.Open {
				t.Fatal("Commands icon did not open the palette")
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			tester.Key(ui.Cmd, ui.KeyBackslash)
			tester.Frame()
			if _, found := tester.AccessByRole(ui.RoleToolbar, "Canvas workspace controls"); found {
				t.Fatal("Focus Canvas still renders the primary toolbar")
			}
			assertBounds()
			click("Exit Focus Canvas")
			assertBounds()

			// The full-width alignment wrappers must not take Canvas input
			// outside the actual pills, even on their same top/bottom rows.
			for _, point := range []ui.Point{{X: 15, Y: 35}, {X: wantBounds.W - 18, Y: wantBounds.H - 18}} {
				before := desktop.workspace.Viewport
				tester.Scroll(ui.Point{X: point.X, Y: point.Y}, 0, 60)
				tester.Frame()
				if after := desktop.workspace.Viewport; after.X != before.X || after.Y != before.Y-30 || after.Zoom != before.Zoom {
					t.Fatalf("wheel at %+v should pan Canvas beside the floating controls: %+v -> %+v", point, before, after)
				}
			}
			click("Camera options")
			click("Reset Zoom")
			assertBounds()
			click("Edit")
			if desktop.modeCommandID == 0 {
				t.Fatal("Edit segment did not submit a real mode transition")
			}
			finishNativeCanvasMode(t, desktop, dispatcher, tester, desktop.modeCommandID)
			assertBounds()
			if state, found := tester.AccessByRole(ui.RoleToggleButton, "Edit"); !found || !state.Checked {
				t.Fatalf("Edit segment did not update: %+v found=%v", state, found)
			}
			if state, found := tester.AccessNamed("Auto Layout"); !found || state.Disabled {
				t.Fatalf("Edit should enable Auto-arrange: %+v found=%v", state, found)
			}
			click("Fit View")
			if desktop.cameraCommandID == 0 {
				t.Fatal("Fit all did not submit a camera change")
			}
			awaitCommand(t, desktop.owner, desktop.cameraCommandID)
			finishNativeCameraUI(t, desktop, dispatcher, tester, desktop.cameraCommandID)
			click(fmt.Sprintf("a.png · %d", fixture.ids["a.png"]))
			for _, action := range []string{"Center Selection", "Camera options", "Start link", "Auto Layout"} {
				if _, found := tester.AccessNamed(action); !found {
					t.Errorf("single selection has no %q action", action)
				}
			}
			if _, found := tester.AccessNamed("Fit View"); found {
				t.Error("idle Fit all action remained after selecting a card")
			}
			openPaletteCommand(t, tester, "locate in assets")
			tester.Frame()
			id := fixture.ids["a.png"]
			if desktop.page != canvasPage || desktop.selectedID != id ||
				len(desktop.canvasDrawers.assetsSelection) != 1 || desktop.canvasDrawers.assetsSelection[0] != id {
				t.Fatal("Locate did not show the exact asset over the intact Canvas")
			}
			assertBounds()
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			click(fmt.Sprintf("a.png · %d", id))
			previewCanvasCardForJourney(t, tester, canvasAssetLabel(id, "a.png"))
			if desktop.lightbox == nil {
				t.Fatal("Preview did not open the real Lightbox")
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if err := testerClickWith(tester, ui.Shift, fmt.Sprintf("b.png · %d", fixture.ids["b.png"])); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			for _, action := range []string{"Center Selection", "Camera options", "Auto Layout"} {
				if _, found := tester.AccessNamed(action); !found {
					t.Errorf("multiple selection has no %q action", action)
				}
			}
		})
	}
}

func TestNativeCanvasSelectionRingMatchesReferenceOutsideCard(t *testing.T) {
	_, _, tester, fixture := openCanvasPointerFixture(t)
	box := canvasPointerCard(t, tester, fixture, "a.png", false)
	y := int(box.Y + box.H/2)
	before := tester.Image().At(int(box.X)-3, y)
	tester.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
	tester.Frame()
	if after := canvasPointerCard(t, tester, fixture, "a.png", true); after != box {
		t.Fatal("Canvas selection changed the card bounds")
	}
	pixels := tester.Image()
	ring := color.NRGBAModel.Convert(pixels.At(int(box.X)-3, y)).(color.NRGBA)
	gap := color.NRGBAModel.Convert(pixels.At(int(box.X)-1, y)).(color.NRGBA)
	if ring != (color.NRGBA{R: 0, G: 103, B: 198, A: 255}) ||
		gap != (color.NRGBA{R: 249, G: 249, B: 248, A: 255}) || before == pixels.At(int(box.X)-3, y) {
		t.Fatalf("expected an external blue ring with a paper gap, got ring=%v gap=%v", ring, gap)
	}
}

func TestNativeCanvasToolbarHintUsesActiveShortcut(t *testing.T) {
	desktop, _, tester, _ := openCanvasPointerFixture(t)
	desktop.runOnUI(func() {
		state := desktop.shortcutState()
		state.overrides = map[string]string{"toggle-assets": "Mod+Shift+B"}
		state.revision++
	})
	tester.Frame()
	button, ok := tester.AccessByRole(ui.RoleToggleButton, "Assets")
	if !ok || !strings.Contains(button.Description, displayShortcutText("Mod+Shift+B")) || button.KeyShortcuts == "" {
		t.Fatalf("Assets control did not expose its rebound keyboard shortcut: %+v", button)
	}
	tester.MoveTo(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tester.Advance(time.Second)
	popup, ok := tester.AccessByRole(ui.RoleTooltip, "")
	if !ok || popup.Bounds.Y < button.Bounds.Y+button.Bounds.H ||
		!tester.HasText("Toggle Assets") || !tester.HasText("B") {
		t.Fatalf("shortcut hint did not appear below the floating control: %+v, %q", popup, tester.Texts())
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tester.Frame()
	if _, shown := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); !shown {
		t.Fatal("the shortcut shown in the hint did not open Assets")
	}
}
