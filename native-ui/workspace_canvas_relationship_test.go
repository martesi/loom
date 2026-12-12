package nativeui

import (
	"image/color"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
	"loom/native-ui/chronolayout"
)

func TestCanvasRelationshipReverseAndUnlinkHistory(t *testing.T) {
	fixture, camera := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	original := before.Relationships[0]
	writePNG(t, filepath.Join(fixture.path, "not-discovered.png"), color.RGBA{R: 50, G: 30, B: 20, A: 255})
	selectPaintedRelationship(t, d, tester, recorder, original.ID)
	rightClickPaintedContextEdge(t, d, tester, recorder, original.ID)
	clickCanvasMenuItem(t, tester, "Reverse relationship")
	awaitCanvasEdit(t, d, dispatcher, tester, "Reverse relationship complete.")
	reversed := original
	reversed.SourceImageID, reversed.DerivedImageID = original.DerivedImageID, original.SourceImageID
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{reversed}, camera)
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if !tester.HasText("1 relationship") || !tester.HasText("Go to source") || !tester.HasText("Go to derived") {
		t.Fatal("Inspector did not show endpoint controls for the selected reversed edge")
	}

	clickCanvasRelationshipUndo(t, d, dispatcher, tester)
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{original}, camera)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{reversed}, camera)

	rightClickPaintedContextEdge(t, d, tester, recorder, original.ID)
	clickCanvasMenuItem(t, tester, "Remove selected relationships")
	awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationship complete.")
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{}, camera)
	if len(d.selectedCanvasEdges) != 0 || rowForName(d.workspace.Assets, "a.png").Paired {
		t.Fatal("unlink retained the edge selection or stale Assets pairing")
	}
	clickCanvasRelationshipUndo(t, d, dispatcher, tester)
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{reversed}, camera)
	if !rowForName(d.workspace.Assets, "a.png").Paired {
		t.Fatal("undo did not restore Assets pairing")
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{}, camera)
	clickCanvasRelationshipUndo(t, d, dispatcher, tester)
	checkCanvasRelationshipState(t, d, fixture.path, before, []service.RelationshipInfo{reversed}, camera)

	reopenedRecorder := &canvasCurveRecorder{}

	reopened, _, window := openNativeArrangeJourney(t, fixture.path, 1440, 960, reopenedRecorder)
	selectPaintedRelationship(t, reopened, window, reopenedRecorder, original.ID)
	window.Key(ui.Cmd, ui.KeyI)
	window.Frame()
	if reopened.workspace.Viewport != camera || !window.HasText("1 relationship") {
		t.Fatalf("reopen lost the reversed relationship or camera: camera=%+v texts=%q", reopened.workspace.Viewport, window.Texts())
	}
}

func TestCanvasRelationshipRejectsStaleAndCyclicReverse(t *testing.T) {
	input := chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}, {ID: "c", Width: 100, Height: 90}},
		Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b", PairingOrder: 1},
			{ID: "bc", Source: "b", Target: "c", PairingOrder: 2},
			{ID: "ac", Source: "a", Target: "c", PairingOrder: 3},
		},
	}
	fixture := seedNativeArrangeFixture(t, "Relationship rejection", input, nativeArrangeFixtureOptions{})
	api := &service.ImageService{}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := api.SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	bID := fixture.ids["b.png"]
	if err := api.SetPosition(fixture.path, bID, 280, 250); err != nil {
		t.Fatal(err)
	}
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	base := canvasRelationshipFixtureSnapshot(t, fixture.path)
	var edgeID int64
	for _, edge := range base.Relationships {
		if edge.SourceImageID == fixture.ids["a.png"] && edge.DerivedImageID == fixture.ids["c.png"] {
			edgeID = edge.ID
		}
	}
	selectPaintedRelationship(t, d, tester, recorder, edgeID)

	// An unrelated box edit makes the displayed layout stale even though
	// the edge identity and endpoints are unchanged.
	if err := api.SetPosition(fixture.path, bID, 285, 265); err != nil {
		t.Fatal(err)
	}
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	repo, err := store.Bootstrap(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	cursor, err := repo.UndoCursor()
	if err != nil {
		t.Fatal(err)
	}
	assertUnchanged := func() {
		t.Helper()
		if got := canvasRelationshipFixtureSnapshot(t, fixture.path); !reflect.DeepEqual(got, before) {
			t.Fatalf("rejected edit partially changed layout: %+v", got)
		}
		if got, err := repo.UndoCursor(); err != nil || got != cursor {
			t.Fatalf("rejected edit changed history cursor: %d, %v, want %d", got, err, cursor)
		}
	}
	rightClickPaintedContextEdge(t, d, tester, recorder, edgeID)
	clickCanvasMenuItem(t, tester, "Reverse relationship")
	awaitCanvasEdit(t, d, dispatcher, tester, "Reverse relationship failed: stale layout revision")
	assertUnchanged()
	if d.workspace.Canvas.Layout.Revision != before.Revision {
		t.Fatal("rejection did not refresh the displayed revision")
	}

	// Reversing A→C would close the existing A→B→C path into a cycle.
	rightClickPaintedContextEdge(t, d, tester, recorder, edgeID)
	clickCanvasMenuItem(t, tester, "Reverse relationship")
	awaitCanvasEdit(t, d, dispatcher, tester, "Reverse relationship failed: linking would create a cycle")
	assertUnchanged()
}

func TestCanvasRelationshipMutationsAreDisabledInView(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "view"); err != nil {
		t.Fatal(err)
	}
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	layout := canvasRelationshipFixtureSnapshot(t, fixture.path)
	selectPaintedRelationship(t, d, tester, recorder, layout.Relationships[0].ID)
	rightClickPaintedContextEdge(t, d, tester, recorder, layout.Relationships[0].ID)
	for _, label := range []string{"Reverse relationship", "Remove selected relationships"} {
		button, ok := tester.AccessByRole(ui.RoleMenuItem, label)
		if !ok || !button.Disabled {
			t.Fatalf("%s is not disabled in View: %+v, found=%v", label, button, ok)
		}
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.Key(0, ui.KeyDelete)
	tester.Key(0, ui.KeyBackspace)
	if d.arrangeCommandID != 0 || !reflect.DeepEqual(layout, canvasRelationshipFixtureSnapshot(t, fixture.path)) {
		t.Fatal("View accepted a key to unlink a relationship")
	}
}

func selectPaintedRelationship(t *testing.T, d *Desktop, tester *ui.Tester, recorder *canvasCurveRecorder, id int64) {
	t.Helper()
	tester.Frame()
	curves := recorder.snapshot()
	for _, curve := range curves {
		if curve.EdgeID != strconv.FormatInt(id, 10) {
			continue
		}
		for _, fraction := range []float64{0.5, 0.4, 0.6, 0.3, 0.7} {
			point := nativeBezierPoint(curve.Points, fraction)
			if nearestCanvasEdge(curves, ui.Point{X: point.X, Y: point.Y}, d.workspace.Viewport.Zoom) != id {
				continue
			}
			tester.ClickAt(ui.Point{X: point.X, Y: point.Y})
			if d.singleCanvasEdgeIDOnUI() == id {
				return
			}
		}
	}
	t.Fatalf("could not select rendered relationship %d, selection=%v, curves=%+v", id, d.selectedCanvasEdges, curves)
}

func clickCanvasRelationshipUndo(t *testing.T, d *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Undo complete.")
}

func canvasRelationshipFixtureSnapshot(t *testing.T, path string) *service.LayoutSnapshot {
	t.Helper()
	state, err := (&service.ImageService{}).GetLayoutSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func checkCanvasRelationshipState(t *testing.T, d *Desktop, path string, original *service.LayoutSnapshot, expected []service.RelationshipInfo, camera service.Viewport) {
	t.Helper()
	saved := canvasRelationshipFixtureSnapshot(t, path)
	if !reflect.DeepEqual(saved.Relationships, expected) || !reflect.DeepEqual(saved.Images, original.Images) ||
		saved.Revision == original.Revision || !reflect.DeepEqual(saved, d.workspace.Canvas.Layout) {
		t.Fatalf("saved relationship or geometry differs: stored=%+v UI=%+v want edges=%+v", saved, d.workspace.Canvas.Layout, expected)
	}
	if d.workspace.Viewport != camera {
		t.Fatalf("relationship edit or replay changed camera: got %+v, want %+v", d.workspace.Viewport, camera)
	}
}

func TestCanvasRelationshipRefreshKeepsNewInspectorPreviewPaths(t *testing.T) {
	fixture, viewport := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	original := canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships[0]
	selectPaintedRelationship(t, d, tester, recorder, original.ID)
	rightClickPaintedContextEdge(t, d, tester, recorder, original.ID)
	clickCanvasMenuItem(t, tester, "Reverse relationship")
	command := d.arrangeCommandID
	if command == 0 {
		t.Fatal("reverse did not queue")
	}
	awaitCommand(t, d.owner, command)

	// The graph result now waits in the dispatcher. Publish a successful
	// Inspector rename first, with the same persisted layout revision.
	api := &service.ImageService{}
	old, err := api.GetImage(fixture.path, original.SourceImageID)
	if err != nil {
		t.Fatal(err)
	}
	renamedPath, err := service.RenameImageFile(fixture.path, old.ID, old.FilePath, "renamed.png")
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := api.GetImage(fixture.path, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	d.runOnUI(func() { d.updateRenamedAssetOnUI(old.FilePath, *renamed) })
	awaitCanvasEdit(t, d, dispatcher, tester, "Reverse relationship complete.")

	for _, image := range d.workspace.Canvas.Images {
		if image.ID == old.ID {
			if image.FilePath != renamedPath || image.FileName != "renamed.png" ||
				image.PreviewURL != renamed.PreviewURL || image.FullURL != renamed.FullURL || posterKey(image) != posterKey(*renamed) {
				t.Fatalf("relationship result restored stale Canvas preview metadata: %+v", image)
			}
			canvasPointerCard(t, tester, fixtureWithRenamedCanvasCard(fixture, old.ID), "renamed.png", false)
			if !tester.HasText("Relationship: b.png to renamed.png") || d.workspace.Viewport != viewport {
				t.Fatalf("relationship result lost the renamed endpoint or camera: %q", tester.Texts())
			}
			return
		}
	}
	t.Fatal("relationship refresh lost renamed Canvas card")
}

func fixtureWithRenamedCanvasCard(fixture nativeArrangeFixture, id int64) nativeArrangeFixture {
	fixture.ids["renamed.png"] = id
	return fixture
}
