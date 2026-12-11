package nativeui

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeViewProjectsUnplacedLinkedImageForCanvasActions(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native View Unplaced Link", chronolayout.Input{
		Nodes: []chronolayout.Node{
			{ID: "source", Width: 210, Height: 130},
			{ID: "derived", Width: 160, Height: 100},
		},
		Edges: []chronolayout.Edge{{ID: "source-derived", Source: "source", Target: "derived", PairingOrder: 1}},
	}, nativeArrangeFixtureOptions{unplacedIDs: map[string]bool{"derived": true}})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, string(workspaceToolbarView)); err != nil {
		t.Fatal(err)
	}
	recorder := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800, recorder)
	if desktop.workspace.Mode != string(workspaceToolbarView) {
		t.Fatalf("startup canvas mode = %q, want View", desktop.workspace.Mode)
	}
	tester.Frame()
	host := committedCanvasBounds(t, tester)
	layoutWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(host.W)/desktop.workspace.Viewport.Zoom)
	spacing := workspaceCanvasGroupSpacing(desktop.workspace)
	snapshot := nativeGeometrySnapshot(t, fixture.path)
	wantBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), layoutWidth, spacing)
	if err != nil {
		t.Fatal(err)
	}
	displayed := displayedCanvasBoxesForMode(
		desktop.workspace.Canvas.Images, desktop.workspace.Canvas.Relationships,
		string(workspaceToolbarView), desktop.workspace.Viewport, layoutWidth, spacing,
	)
	if len(displayed) != 2 || len(wantBoxes) != 2 {
		t.Fatalf("View projection omitted an unplaced linked image: displayed=%#v expected=%#v", displayed, wantBoxes)
	}
	wantByID := modeBoxesByID(wantBoxes)
	for _, box := range displayed {
		want, ok := wantByID[box.layoutBox.ID]
		if !ok || box.layoutBox != want {
			t.Errorf("View card %q uses %#v, want Wails graph projection %#v", box.layoutBox.ID, box.layoutBox, want)
		}
		card := nativeCanvasCardBounds(t, tester, box.item)
		wantBounds := ui.Rect{
			X: host.X + float32(want.X*desktop.workspace.Viewport.Zoom+desktop.workspace.Viewport.X),
			Y: host.Y + float32(want.Y*desktop.workspace.Viewport.Zoom+desktop.workspace.Viewport.Y),
			W: float32(want.Width * desktop.workspace.Viewport.Zoom),
			H: float32(want.Height * desktop.workspace.Viewport.Zoom),
		}
		if !nativeRectsMatch(card, wantBounds) {
			t.Errorf("View card %q bounds = %#v, want projected bounds %#v", box.item.FileName, card, wantBounds)
		}
	}
	curves := recorder.snapshot()
	if len(curves) != 1 || curves[0].Source != fmt.Sprint(fixture.ids["source.png"]) ||
		curves[0].Target != fmt.Sprint(fixture.ids["derived.png"]) {
		t.Fatalf("startup View did not draw the linked unplaced endpoint: %#v", curves)
	}
	if err := tester.Click(fmt.Sprintf("derived.png · %d", fixture.ids["derived.png"])); err != nil {
		t.Fatalf("select projected unplaced linked image: %v", err)
	}
	tester.Frame()
	if desktop.selectedID != fixture.ids["derived.png"] {
		t.Fatalf("projected unplaced linked image was not selectable: selected=%d want=%d", desktop.selectedID, fixture.ids["derived.png"])
	}

	wantFit, err := fitViewportForBoxes(wantBoxes, float64(host.W), float64(host.H))
	if err != nil {
		t.Fatal(err)
	}
	// Wails shows Fit all in the idle dock only. The keyboard route remains
	// available while the unplaced relationship endpoint is selected.
	tester.Key(ui.Shift, ui.Key1)
	tester.Frame()
	fitID := desktop.cameraCommandID
	if fitID == 0 {
		t.Fatal("Fit did not enqueue a viewport command for the linked View projection")
	}
	awaitCommand(t, desktop.owner, fitID)
	finishNativeCameraUI(t, desktop, dispatcher, tester, fitID)
	if desktop.workspace.Viewport != wantFit {
		t.Fatalf("Fit viewport = %#v, want projection of both linked images %#v", desktop.workspace.Viewport, wantFit)
	}

	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	arranged, found := desktop.owner.Outcome(arrangeID)
	if !found || arranged.Status != commandSucceeded || arranged.Arrange == nil || arranged.Arrange.Canvas == nil {
		t.Fatalf("Arrange of linked graph with an unplaced image = %#v found=%t", arranged, found)
	}
	if image := findCanvasImage(t, arranged.Arrange.Canvas, fixture.ids["derived.png"]); !image.Placed {
		t.Fatalf("Arrange did not include the unplaced linked image: %#v", image)
	}
	assertNativeArrangePositions(t, fixture, fixture.input, arranged.Arrange.LayoutWidth, arranged.Arrange.GroupSpacing, arranged.Arrange.Canvas)
}

func TestNativeEmptyCanvasUsesReferencePrompt(t *testing.T) {
	for _, hasAssets := range []bool{false, true} {
		t.Run(fmt.Sprint(hasAssets), func(t *testing.T) {
			var input chronolayout.Input
			if hasAssets {
				input.Nodes = []chronolayout.Node{{ID: "loose", Width: 180, Height: 110}}
			}
			fixture := seedNativeArrangeFixture(t, "Native Empty Canvas", input, nativeArrangeFixtureOptions{})
			desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 680, 480)
			hint := "Import media or drop files onto the canvas."
			if hasAssets {
				hint = "Drag an asset from Assets onto the canvas."
			}
			if _, ok := tester.AccessByRole(ui.RoleHeading, "Start with an asset"); !ok ||
				!tester.HasText(hint) || !tester.HasText("Ctrl/Cmd-drag image → image to create a relationship.") {
				t.Fatalf("empty View prompt (catalog=%t) is incomplete: %q", hasAssets, tester.Texts())
			}
			id := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
			if result := finishNativeCanvasMode(t, desktop, dispatcher, tester, id); result.Status != commandSucceeded {
				t.Fatalf("switch to Edit: %#v", result)
			}
			if tester.HasText("Start with an asset") == hasAssets {
				t.Fatalf("wrong populated Edit prompt state (catalog=%t): %q", hasAssets, tester.Texts())
			}
		})
	}
}

func TestNativeModeHistoryCapturesDisplayedRectsAcrossEditViewEdit(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Displayed Mode History", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "source", Width: 180, Height: 110}, {ID: "derived", Width: 130, Height: 90}},
		Edges: []chronolayout.Edge{{ID: "source-derived", Source: "source", Target: "derived", PairingOrder: 1}},
	}, nativeArrangeFixtureOptions{unplacedIDs: map[string]bool{"derived": true}})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.Mode != string(workspaceToolbarEdit) {
		t.Fatalf("loaded canvas mode = %q, want Edit", desktop.workspace.Mode)
	}
	host := committedCanvasBounds(t, tester)
	layoutWidth := workspaceCanvasLayoutWidth(desktop.workspace, float64(host.W)/desktop.workspace.Viewport.Zoom)
	spacing := workspaceCanvasGroupSpacing(desktop.workspace)
	initialDisplayed := displayedCanvasBoxesForMode(
		desktop.workspace.Canvas.Images, desktop.workspace.Canvas.Relationships,
		string(workspaceToolbarEdit), desktop.workspace.Viewport, layoutWidth, spacing,
	)
	if len(initialDisplayed) != 2 {
		t.Fatalf("Edit display omitted the staged linked image: %#v", initialDisplayed)
	}
	var firstBefore []service.GeometryUpdate
	desktop.modeCommit = func(path, revision string, expected, before, after []service.GeometryUpdate) error {
		firstBefore = append([]service.GeometryUpdate(nil), before...)
		return nil
	}
	id := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	if result := finishNativeCanvasMode(t, desktop, dispatcher, tester, id); result.Status != commandSucceeded {
		t.Fatalf("Edit to View transition: %#v", result)
	}
	for _, box := range initialDisplayed {
		imageID, err := strconv.ParseInt(box.layoutBox.ID, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if got := geometryForID(t, firstBefore, imageID); !geometryMatchesBox(got, box.layoutBox) {
			t.Errorf("Edit-to-View history before for image %d = %#v, want displayed staged rect %#v", imageID, got, box.layoutBox)
		}
	}
	desktop.modeCommit = nil
	id = clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	if result := finishNativeCanvasMode(t, desktop, dispatcher, tester, id); result.Status != commandSucceeded {
		t.Fatalf("View to Edit transition: %#v", result)
	}
	undo := &service.UndoService{}
	result, err := undo.Undo(fixture.path)
	if err != nil || result == nil || !result.Applied {
		t.Fatalf("undo Edit/View layout = %#v, err=%v", result, err)
	}
	canvas, err := (&service.ImageService{}).LoadCanvas(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	restored := displayedCanvasBoxesForMode(canvas.Images, canvas.Relationships,
		string(workspaceToolbarEdit), desktop.workspace.Viewport, layoutWidth, spacing)
	if len(restored) != len(initialDisplayed) {
		t.Fatalf("restored Edit display count = %d, want %d: %#v", len(restored), len(initialDisplayed), restored)
	}
	for index, want := range initialDisplayed {
		if restored[index].layoutBox != want.layoutBox {
			t.Errorf("undo did not restore displayed rectangle for %d: got=%#v want=%#v", want.item.ID, restored[index].layoutBox, want.layoutBox)
		}
	}
}

func geometryForID(t *testing.T, geometries []service.GeometryUpdate, id int64) service.GeometryUpdate {
	t.Helper()
	for _, geometry := range geometries {
		if geometry.ImageID == id {
			return geometry
		}
	}
	t.Fatalf("geometry history omitted image %d: %#v", id, geometries)
	return service.GeometryUpdate{}
}

func geometryMatchesBox(geometry service.GeometryUpdate, box chronolayout.Box) bool {
	return geometry.X != nil && geometry.Y != nil && geometry.W != nil && geometry.H != nil &&
		*geometry.X == box.X && *geometry.Y == box.Y && *geometry.W == box.Width && *geometry.H == box.Height
}
