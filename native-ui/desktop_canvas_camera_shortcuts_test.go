package nativeui

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeCanvasViewCameraShortcuts(t *testing.T) {
	for _, mode := range []string{"view", "edit"} {
		t.Run(mode, func(t *testing.T) {
			fixture := seedNativeModeFixture(t, "Canvas camera shortcut fixture")
			if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, mode); err != nil {
				t.Fatal(err)
			}
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 900)
			geometry := nativeGeometrySnapshot(t, fixture.path)
			setNativeWorkspaceZoom(t, d, dispatcher, tester, 1.7)
			api := &service.ImageService{}
			press := func(mods ui.Modifiers, key ui.Key, want service.Viewport) {
				t.Helper()
				tester.Key(mods, key)
				awaitCurrentCamera(t, d, dispatcher, tester, api, want)
			}
			press(ui.Cmd, ui.KeyEqual, zoomViewport(d.workspace.Viewport, 1.2))
			press(ui.Cmd, ui.KeyMinus, zoomViewport(d.workspace.Viewport, 1/1.2))
			bounds := committedCanvasBounds(t, tester)
			reset, ok := resetCameraViewport(d.workspace.Viewport, bounds)
			if !ok {
				t.Fatal("invalid reset fixture")
			}
			press(ui.Cmd, ui.Key0, reset)

			width := workspaceCanvasLayoutWidth(d.workspace, float64(bounds.W)/d.workspace.Viewport.Zoom)
			var boxes []chronolayout.Box
			for _, box := range d.workspace.canvasWorldBoxes(mode, width, workspaceCanvasGroupSpacing(d.workspace)) {
				boxes = append(boxes, box.layout)
			}
			fit, err := fitViewportForBoxes(boxes, float64(bounds.W), float64(bounds.H))
			if err != nil {
				t.Fatal(err)
			}
			press(ui.Shift, ui.Key1, fit)
			if after := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(geometry, after) {
				t.Fatal("camera shortcuts changed persistent Canvas geometry")
			}

			if err := tester.Click("Assets"); err != nil {
				t.Fatal(err)
			}
			if err := tester.Click("Search Assets"); err != nil {
				t.Fatal(err)
			}
			intent := d.cameraIntentSequence
			tester.Key(ui.Shift, ui.Key1)
			tester.Key(ui.Cmd, ui.KeyEqual)
			if !tester.Focused("Search Assets") || d.cameraIntentSequence != intent {
				t.Fatal("Canvas camera shortcuts took input from the drawer's search field")
			}
		})
	}
}

func TestNativeEmptyCanvasAllowsZoomButNotFit(t *testing.T) {
	for _, mode := range []string{"view", "edit"} {
		t.Run(mode, func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Empty Canvas keyboard fixture", chronolayout.Input{}, nativeArrangeFixtureOptions{})
			if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, mode); err != nil {
				t.Fatal(err)
			}
			d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
			setNativeWorkspaceZoom(t, d, dispatcher, tester, 1.7)
			api := &service.ImageService{}
			fitIntent := d.cameraIntentSequence
			tester.Key(ui.Shift, ui.Key1)
			if fit, found := tester.AccessByRole(ui.RoleButton, "Fit View"); !found || !fit.Disabled || d.cameraIntentSequence != fitIntent {
				t.Fatal("an empty Canvas accepted Fit all")
			}
			wantZoom := zoomViewport(d.workspace.Viewport, 1.2)
			tester.Key(ui.Cmd, ui.KeyEqual)
			if d.cameraIntentSequence == fitIntent {
				t.Fatal("Zoom in was incorrectly disabled along with Fit all")
			}
			awaitCurrentCamera(t, d, dispatcher, tester, api, wantZoom)
			wantReset, ok := resetCameraViewport(d.workspace.Viewport, committedCanvasBounds(t, tester))
			if !ok {
				t.Fatal("invalid reset fixture")
			}
			tester.Key(ui.Cmd, ui.Key0)
			awaitCurrentCamera(t, d, dispatcher, tester, api, wantReset)
		})
	}
}
