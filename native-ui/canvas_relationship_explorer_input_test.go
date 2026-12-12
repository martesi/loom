package nativeui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasRelationshipExplorerPointerScrollAndActivateDeepEndpoint(t *testing.T) {
	runDeepRelationshipInspectorJourney(t, false, false)
}

func TestCanvasRelationshipExplorerKeyboardScrollAndActivateDeepEndpoint(t *testing.T) {
	runDeepRelationshipInspectorJourney(t, true, false)
}

func runDeepRelationshipInspectorJourney(t *testing.T, keyboard, fromAssets bool) {
	t.Helper()
	const width, height = 1000, 500
	d, dispatcher, tester, ids, rootID, deepID := newDeepRelationshipJourney(t, width, height)
	fitProjectedCanvas(t, d, dispatcher, tester)
	clickCanvasAsset(t, tester, d, rootID, "root.png")
	if fromAssets {
		if err := tester.Click("Assets"); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click("Search Assets"); err != nil {
			t.Fatal(err)
		}
		tester.Type("root.png")
		if err := tester.Click(assetListItemLabel(rootID, "root.png")); err != nil {
			t.Fatal(err)
		}
		if !d.drawerOwnsAssetSelectionOnUI() {
			t.Fatal("Assets drawer did not own the selected source")
		}
	}
	openRelationshipInspector(t, d, dispatcher, tester)
	window := ui.Rect{W: width, H: height}
	owner := relationshipInspectorScroll(t, tester, window)
	if d.canvasRelScroll.Y() != 0 || d.canvasRelScroll.MaxY() == 0 {
		t.Fatalf("Inspector scroll did not start at TOP: %+v", d.canvasRelScroll)
	}
	first, deep := "Go to derived asset target-00.png", "Go to derived asset target-19.png"
	belowLimit := "Go to derived asset target-20.png"
	if _, ok := tester.AccessByRole(ui.RoleButton, belowLimit); !ok {
		t.Fatal("Inspector dropped relationships after the twentieth row")
	}
	if button := requirePageButton(t, tester, d, canvasPage, deep); rectContainedBy(button.Bounds, owner) {
		t.Fatalf("deep relationship started visible: %+v", button.Bounds)
	}
	if err := tester.Click(deep); err == nil {
		t.Fatal("a clipped relationship action was hit-testable")
	}
	otherY := d.assetDetailsScroll.Y()
	before := d.workspace.Viewport
	if keyboard {
		tabToRelationshipButton(t, tester, first, 120)
	}
	scrollToRelationshipAction(t, d, tester, deep, window, keyboard)
	if d.assetDetailsScroll.Y() != otherY || d.workspace.Viewport != before {
		t.Fatalf("Inspector scrolling moved another surface: camera=%+v non-Inspector offset=%f", d.workspace.Viewport, d.assetDetailsScroll.Y())
	}
	if keyboard {
		tabToRelationshipButton(t, tester, deep, 120)
		tester.Key(0, ui.KeyEnter)
	} else if err := tester.Click(deep); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	requireCenteredRelationshipEndpoint(t, d, dispatcher, tester, deepID, "target-19.png", before.Zoom)
	if d.selectedID == ids["target-00.png"] || d.drawerOwnsAssetSelectionOnUI() {
		t.Fatal("Go did not replace the originating selection with the exact Canvas target")
	}
	awaitInspectorReady(t, d, dispatcher, tester)
	if record := d.inspector.records[0].image; record.ID != deepID || !record.Missing {
		t.Fatalf("missing source lost its Inspector state: %+v", record)
	}
}

func openRelationshipInspector(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	if err := tester.Click("Inspector"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	awaitInspectorReady(t, d, dispatcher, tester)
}

func relationshipInspectorScroll(t *testing.T, tester *ui.Tester, window ui.Rect) ui.Rect {
	t.Helper()
	owner, ok := tester.AccessByRole(ui.RoleRegion, "Inspector details")
	if !ok || !rectContainedBy(owner.Bounds, window) {
		t.Fatalf("Inspector scroll owner outside physical window: %+v", owner.Bounds)
	}
	return owner.Bounds
}

func scrollToRelationshipAction(t *testing.T, d *Desktop, tester *ui.Tester, label string, window ui.Rect, keyboard bool) {
	t.Helper()
	for range 40 {
		button := requirePageButton(t, tester, d, canvasPage, label)
		owner := relationshipInspectorScroll(t, tester, window)
		if rectContainedBy(button.Bounds, owner) {
			return
		}
		prev := d.canvasRelScroll.Y()
		if keyboard {
			tester.Key(0, ui.KeyPageDown)
		} else {
			delta := float32(180)
			if button.Bounds.Y < owner.Y {
				delta = -delta
			}
			// Scroll the Inspector gutter, not the nested prompt editor.
			tester.Scroll(ui.Point{X: owner.X + 2, Y: owner.Y + owner.H/2}, 0, delta)
		}
		tester.Frame()
		if d.canvasRelScroll.Y() == prev {
			t.Fatalf("Inspector did not scroll to %q: button=%+v viewport=%+v offset=%f focus=%+v",
				label, button.Bounds, owner, prev, focusedAccess(tester))
		}
	}
	t.Fatalf("Inspector did not reveal %q", label)
}

func tabToRelationshipButton(t *testing.T, tester *ui.Tester, label string, limit int) {
	t.Helper()
	for range limit {
		if btn, ok := tester.AccessByRole(ui.RoleButton, label); ok && btn.Focused {
			return
		}
		tester.Key(0, ui.KeyTab)
	}
	t.Fatalf("Tab did not focus %q", label)
}

func requireCenteredRelationshipEndpoint(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, id int64, name string, zoom float64) {
	t.Helper()
	if d.page != canvasPage || d.selectedID != id || len(d.selectedCanvasEdges) != 0 || d.cameraCommandID == 0 {
		t.Fatalf("Go selected %d on page %v; expected Canvas asset %d and camera save, edges=%v camera=%d",
			d.selectedID, d.page, id, d.selectedCanvasEdges, d.cameraCommandID)
	}
	cameraID := d.cameraCommandID
	awaitCommand(t, d.owner, cameraID)
	finishNativeCameraUI(t, d, dispatcher, tester, cameraID)
	viewport := d.workspace.Viewport
	saved, err := (&service.ImageService{}).GetViewport(d.workspace.Repository.Path)
	if err != nil || saved == nil || *saved != viewport || viewport.Zoom != zoom {
		t.Fatalf("Go failed to persist centered camera at unchanged zoom: saved=%+v current=%+v zoom=%f err=%v", saved, viewport, zoom, err)
	}
	box := requirePageButton(t, tester, d, canvasPage, canvasAssetLabel(id, name)).Bounds
	canvas := committedCanvasBounds(t, tester)
	if math.Abs(float64(box.X+box.W/2-(canvas.X+canvas.W/2))) > 1 ||
		math.Abs(float64(box.Y+box.H/2-(canvas.Y+canvas.H/2))) > 1 {
		t.Fatalf("Go did not center its Canvas target: card=%+v canvas=%+v", box, canvas)
	}
}
