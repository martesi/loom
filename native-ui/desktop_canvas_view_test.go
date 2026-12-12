package nativeui

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeFitSelectionFramesCardsWithoutMovingThem(t *testing.T) {
	for _, mode := range []string{"view", "edit"} {
		t.Run(mode, func(t *testing.T) {
			fixture := seedNativeModeFixture(t, "Fit Selected Cards")
			if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, mode); err != nil {
				t.Fatal(err)
			}
			desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 900)
			button, ok := tester.AccessByRole(ui.RoleButton, "Fit selection")
			if !ok || !button.Disabled {
				t.Fatalf("Fit selection enabled without a selection: %+v found=%v", button, ok)
			}
			before := nativeGeometrySnapshot(t, fixture.path)
			host := committedCanvasBounds(t, tester)
			w := desktop.workspace
			width := workspaceCanvasLayoutWidth(w, float64(host.W)/w.Viewport.Zoom)
			name := "a.png"
			if mode == "edit" {
				// Saved Edit can stack the loose card over a.png at the origin.
				name = "c.png"
			}
			id := fixture.ids[name]
			label := fmt.Sprintf("%s · %d", name, id)
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if desktop.selectedID != id {
				t.Fatalf("selected %d, want %d", desktop.selectedID, id)
			}
			var second int64
			if mode == "edit" {
				second = fixture.ids["b.png"]
				if err := testerClickWith(tester, ui.Shift, fmt.Sprintf("b.png · %d", second)); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
				if len(desktop.selectedCanvasIDs) != 1 {
					t.Fatalf("Edit did not select both cards: %d and %v", desktop.selectedID, desktop.selectedCanvasIDs)
				}
			}
			var box []chronolayout.Box
			for _, node := range w.canvasWorldBoxes(mode, width, workspaceCanvasGroupSpacing(w)) {
				if node.item.ID == id || node.item.ID == second {
					box = append(box, node.layout)
				}
			}
			want, err := fitViewportForBoxes(box, float64(host.W), float64(host.H))
			if err != nil {
				t.Fatal(err)
			}
			if mode == "view" {
				tester.Key(ui.Shift, ui.Key2)
			} else {
				if err := tester.Click("Show commands"); err != nil {
					t.Fatal(err)
				}
				tester.Type("fit selection")
				if option, ok := tester.AccessByRole(ui.RoleListItem, "Fit selection"); !ok || option.Disabled {
					t.Fatalf("Fit selection palette command = %+v found=%v", option, ok)
				}
				tester.Key(0, ui.KeyEnter)
			}
			tester.Frame()
			command := desktop.cameraCommandID
			if command == 0 {
				t.Fatal("Fit Selection did not submit a camera save")
			}
			awaitCommand(t, desktop.owner, command)
			finishNativeCameraUI(t, desktop, dispatcher, tester, command)
			if got := mustGetNativeViewport(t, fixture.path); got == nil || *got != want || w.Viewport != want {
				t.Fatalf("Fit Selection live=%+v saved=%+v, want %+v", w.Viewport, got, want)
			}
			if after := nativeGeometrySnapshot(t, fixture.path); !reflect.DeepEqual(before, after) {
				t.Fatal("Fit Selection changed stored placement or relationships")
			}
		})
	}
}

func TestNativeFocusCanvasHidesChromeAndRestoresCanvasFocus(t *testing.T) {
	fixture := seedNativeModeFixture(t, "Focus mode fixture")
	desktop, _, tester := openNativeArrangeJourney(t, fixture.path, 680, 480)
	for _, width := range []float32{1000, 680} {
		tester.Resize(float32(int(width)), float32(480))
		tester.Frame()
		for _, label := range []string{"Fit all", "Fit selection", "Reset 100%", "Auto-arrange", "View", "Edit", "Show commands"} {
			control, ok := tester.AccessNamed(label)
			if !ok || control.Bounds.X < 0 || control.Bounds.X+control.Bounds.W > width {
				t.Fatalf("%q is clipped at %.0f px: %+v found=%v", label, width, control.Bounds, ok)
			}
		}
	}
	normal := committedCanvasBounds(t, tester)
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	focused := committedCanvasBounds(t, tester)
	if !desktop.focusCanvas || focused != normal || !tester.Focused("Canvas viewport") {
		t.Fatalf("Focus Canvas bounds or focus: normal=%+v focused=%+v active=%v text=%q", normal, focused, desktop.focusCanvas, tester.Texts())
	}
	if tester.HasText("Show commands") {
		t.Fatal("Focus Canvas kept the workspace header")
	}
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Canvas relationships"); ok {
		t.Fatal("Focus Canvas kept the relationships panel")
	}
	exit, ok := tester.AccessByRole(ui.RoleButton, "Exit Focus Canvas")
	if !ok {
		t.Fatal("Focus Canvas has no accessible exit")
	}
	tester.MoveTo(ui.Point{X: exit.Bounds.X + exit.Bounds.W/2, Y: exit.Bounds.Y + exit.Bounds.H/2})
	tester.Frame()
	if expanded, _ := tester.AccessByRole(ui.RoleButton, "Exit Focus Canvas"); expanded.Bounds.W <= exit.Bounds.W {
		t.Fatal("the Focus Canvas exit did not reveal its label on hover")
	}
	if err := tester.Click("Exit Focus Canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.focusCanvas || committedCanvasBounds(t, tester) != normal || !tester.Focused("Canvas viewport") {
		t.Fatalf("Exit did not restore the original layout and Canvas focus: %q", tester.Texts())
	}
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	if !desktop.focusCanvas {
		t.Fatal("keyboard shortcut did not enter Focus Canvas")
	}
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	if desktop.focusCanvas || !tester.Focused("Canvas viewport") {
		t.Fatal("keyboard shortcut did not exit Focus Canvas with Canvas focus")
	}
	if err := tester.Click("Show commands"); err != nil {
		t.Fatal(err)
	}
	tester.Type("toggle focus canvas")
	if option, ok := tester.AccessByRole(ui.RoleListItem, "Toggle Focus Canvas"); !ok || option.Disabled {
		t.Fatalf("Focus Canvas palette command = %+v found=%v", option, ok)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !desktop.focusCanvas || !tester.Focused("Canvas viewport") {
		t.Fatal("palette command did not enter Focus Canvas with Canvas focus")
	}
}

func TestNativeFocusCanvasKeepsPinnedDrawersWhenRestored(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	click("Pin Assets drawer")
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	click("Pin Inspector drawer")
	click("Search Assets")
	tester.Type("b.png")
	tester.Frame()
	click(assetListItemLabel(fixture.ids["b.png"], "b.png"))
	awaitInspectorReady(t, d, dispatcher, tester)
	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	for _, label := range []string{"Pinned Assets", "Pinned Inspector"} {
		if _, ok := tester.AccessByRole(ui.RoleRegion, label); ok {
			t.Fatalf("Focus Canvas kept %q", label)
		}
	}
	click("Exit Focus Canvas")
	for _, label := range []string{"Pinned Assets", "Pinned Inspector"} {
		if _, ok := tester.AccessByRole(ui.RoleRegion, label); !ok {
			t.Fatalf("Exit Focus Canvas did not restore %q", label)
		}
	}
	if d.selectedID != 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["b.png"]}) || d.inspector == nil || !d.inspector.docked || !tester.Focused("Canvas viewport") {
		t.Fatal("Focus Canvas did not restore the drawers with the same selection and Canvas focus")
	}
}
