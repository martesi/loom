package nativeui

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestNativeLinuxCanvasFitUsesShiftedDigitPositions(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Physical Canvas fit")
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(fixture.path); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	window := ui.NewTester(d.View, float32(1200), float32(800))
	if err := window.Click(filepath.Base(fixture.path)); err != nil {
		t.Fatal(err)
	}
	awaitDesktopWorkspace(t, d, dispatcher)
	window.Frame()
	if d.page != canvasPage {
		t.Fatal("fixture did not open Canvas from Recents")
	}
	before := nativeGeometrySnapshot(t, fixture.path)
	key := func(mods ui.Modifiers, code ui.KeyCode) {
		window.CodeDown(mods, code)
		window.CodeUp(mods, code)
		window.Frame()
	}
	lastID := d.cameraCommandID
	unchanged := func(reason string) {
		t.Helper()
		if d.cameraCommandID != lastID {
			t.Fatalf("%s unexpectedly submitted Fit", reason)
		}
	}
	applied := func(reason string) service.Viewport {
		t.Helper()
		command := d.cameraCommandID
		if command == 0 || command == lastID {
			t.Fatalf("%s did not submit Fit", reason)
		}
		lastID = command
		awaitCommand(t, d.owner, command)
		finishNativeCameraUI(t, d, dispatcher, window, command)
		saved := mustGetNativeViewport(t, fixture.path)
		if saved == nil || *saved != d.workspace.Viewport {
			t.Fatalf("%s did not persist applied camera: %+v", reason, saved)
		}
		return *saved
	}
	key(ui.Shift, ui.CodeDigit2)
	unchanged("empty selection")
	key(ui.Shift, ui.CodeDigit1)
	initialFit := applied("physical Shift+Digit1 from the opened Canvas")

	// The restored loose card at the origin can cover a.png. Use an
	// unobstructed card to exercise the same shifted-key routes.
	if err := window.Click(fmt.Sprintf("b.png · %d", fixture.ids["b.png"])); err != nil {
		t.Fatal(err)
	}
	key(0, ui.CodeDigit2)
	unchanged("digit without Shift")
	key(ui.Shift|ui.Ctrl, ui.CodeDigit2)
	unchanged("extra Ctrl")
	key(ui.Shift, ui.CodeDigit3)
	unchanged("different digit position")
	key(ui.Shift, ui.CodeNumpad2)
	unchanged("keypad position")
	window.KeyRepeat(ui.Shift, ui.Key1)
	window.Frame()
	unchanged("auto-repeat")

	window.Key(ui.Cmd, ui.KeyK)
	key(ui.Shift, ui.CodeDigit2)
	window.Type("@")
	window.Frame()
	if !d.palette.Open || d.palette.Query != "@" {
		t.Fatal("the shifted digit escaped the focused palette search")
	}
	unchanged("focused palette")
	window.Key(0, ui.KeyEscape)

	window.Key(ui.Cmd, ui.KeyComma)
	key(ui.Shift, ui.CodeDigit2)
	if !d.settingsOpen {
		t.Fatal("physical fit closed Settings")
	}
	unchanged("Settings")
	window.Key(0, ui.KeyEscape)
	window.Key(ui.Cmd, ui.KeyBackslash)
	if !d.focusCanvas {
		t.Fatal("fixture did not enter Focus Canvas")
	}

	key(ui.Shift, ui.CodeDigit2)
	selectedFit := applied("physical Shift+Digit2 in Focus Canvas")
	key(ui.Shift, ui.CodeDigit1)
	finalFit := applied("physical Shift+Digit1 in Focus Canvas")
	if selectedFit.Zoom <= finalFit.Zoom || finalFit != initialFit {
		t.Fatalf("fit camera mismatch: initial all=%+v selection=%+v final all=%+v", initialFit, selectedFit, finalFit)
	}
	window.Key(ui.Cmd, ui.KeyBackslash)
	if err := window.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if err := window.Click("Search Assets"); err != nil {
		t.Fatal(err)
	}
	key(ui.Shift, ui.CodeDigit1)
	window.Type("!")
	window.Frame()
	if !window.Focused("Search Assets") {
		t.Fatal("physical Fit took focus from Assets search")
	}
	unchanged("focused Assets search")
	if after := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(before, after) {
		t.Fatal("physical Fit changed stored placement or relationships")
	}
}

func TestNativeLinuxPendingCanvasFitKeepsOriginalIntent(t *testing.T) {
	queue := func(d *Desktop, code ui.KeyCode) {
		d.observeCanvasFitKeys(nil, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Shift, Code: code})
	}
	for _, scenario := range []string{"Assets owns selection", "new primary card", "added secondary card", "newer camera intent"} {
		t.Run(scenario, func(t *testing.T) {
			d, _, window, fixture := openCanvasPointerFixture(t)
			a, b := fixture.ids["a.png"], fixture.ids["b.png"]
			clickCanvasAsset(t, window, d, a, "a.png")
			if scenario == "Assets owns selection" {
				openCatalogDrawer(t, window)
				clickDrawerPaletteControl(t, window, assetListItemLabel(b, "b.png"))
				if !d.canvasSelectionUsesAssetsOnUI() {
					t.Fatal("fixture did not make Assets the active selection surface")
				}
			}
			if scenario == "newer camera intent" {
				queue(d, ui.CodeDigit1)
			} else {
				queue(d, ui.CodeDigit2)
			}
			d.runOnUI(func() {
				switch scenario {
				case "Assets owns selection", "new primary card":
					d.selectCanvasAssetOnUI(b)
				case "added secondary card":
					d.setCanvasSelectionOnUI([]int64{a, b})
				case "newer camera intent":
					camera := d.workspace.Viewport
					camera.Zoom *= 1.2
					d.changeCameraOnUI(camera)
				}
			})
			intent := d.cameraIntentSequence
			command := d.cameraCommandID
			viewport := d.workspace.Viewport
			window.Frame()
			if d.cameraIntentSequence != intent || d.cameraCommandID != command || d.workspace.Viewport != viewport {
				t.Fatal("pending Fit executed after its original eligibility, selection, or camera changed")
			}
		})
	}
}

func TestNativeLinuxPendingCanvasFitDoesNotFollowEditorFocus(t *testing.T) {
	for _, transition := range []string{"Tab", "primary click", "window blur"} {
		t.Run(transition, func(t *testing.T) {
			d, _, window, _ := openCanvasPointerFixture(t)
			openCatalogDrawer(t, window)
			if err := window.Click("Search Assets"); err != nil {
				t.Fatal(err)
			}
			window.Frame()
			if !window.Focused("Search Assets") {
				t.Fatal("fixture did not focus Assets search")
			}
			intent := d.cameraIntentSequence
			// Run the raw observer without the Tester's automatic repaint.
			d.observeCanvasFitKeys(nil, ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Shift, Code: ui.CodeDigit1})
			switch transition {
			case "Tab":
				window.Key(0, ui.KeyTab)
			case "primary click":
				clickDrawerPaletteControl(t, window, "Collapse Assets shelf")
			case "window blur":
				window.SetFocused(false)
			}
			window.Frame()
			if (transition != "window blur" && window.Focused("Search Assets")) || d.cameraIntentSequence != intent {
				t.Fatal("a key pressed in Assets search moved the camera after focus left")
			}
			if transition == "window blur" {
				window.SetFocused(true)
				window.Key(0, ui.KeyTab)
			}
			// The guard applies to the old key, not an eligible later key.
			window.CodeDown(ui.Shift, ui.CodeDigit1)
			window.CodeUp(ui.Shift, ui.CodeDigit1)
			window.Frame()
			if d.cameraIntentSequence == intent {
				t.Fatal("a fresh Fit All did not work after focus left Assets search")
			}
		})
	}
}
