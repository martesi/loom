package nativeui

import (
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasBatchUnlinkKeysAndPaletteReplayExactEdges(t *testing.T) {
	fixture, camera, targets, survivor := seedCanvasBatchUnlinkFixture(t)
	path := fixture.path
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, path, 1440, 960, recorder)
	original := canvasRelationshipFixtureSnapshot(t, path)
	history := countNativeArrangeHistory(t, path)
	selectTargets := func(t *testing.T) {
		t.Helper()
		clickCanvasEdgeWithModifiers(t, d, tester, recorder, targets[1], 0)
		clickCanvasEdgeWithModifiers(t, d, tester, recorder, targets[0], ui.Shift)
		if len(d.selectedCanvasEdges) != 2 || d.singleCanvasEdgeIDOnUI() != 0 {
			t.Fatalf("expected two mounted selected edges, got %v", d.selectedCanvasEdges)
		}
	}
	unlinked := []service.RelationshipInfo{survivor}
	for _, action := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"Delete", func(t *testing.T) { tester.Key(0, ui.KeyDelete) }},
		{"Backspace", func(t *testing.T) { tester.Key(0, ui.KeyBackspace) }},
		{"palette", func(t *testing.T) { runWorkspaceCommand(t, d, tester, "remove-selected-relationships") }},
	} {
		if !t.Run(action.name, func(t *testing.T) {
			selectTargets(t)
			action.run(t)
			awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationships complete.")
			checkCanvasRelationshipState(t, d, path, original, unlinked, camera)
			if countNativeArrangeHistory(t, path) != history+1 || len(d.selectedCanvasEdges) != 0 || d.trashConfirmation != nil {
				t.Fatal("batch unlink must add one graph entry, clear only edge selection, and never open Trash")
			}
			clickCanvasRelationshipUndo(t, d, dispatcher, tester)
			checkCanvasRelationshipState(t, d, path, original, original.Relationships, camera)
		}) {
			return // later phases depend on the preceding successful Undo
		}
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	checkCanvasRelationshipState(t, d, path, original, unlinked, camera)
	reopened, _, _ := openNativeArrangeJourney(t, path, 1440, 960)
	checkCanvasRelationshipState(t, reopened, path, original, unlinked, camera)
}

func TestCanvasBatchUnlinkRejectsStaleRevisionWithoutPartialRemoval(t *testing.T) {
	fixture, camera, targets, _ := seedCanvasBatchUnlinkFixture(t)
	path := fixture.path
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, path, 1440, 960, recorder)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, targets[0], 0)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, targets[1], ui.Shift)
	if err := (&service.ImageService{}).SetPosition(path, fixture.ids["c.png"], 600, 314); err != nil {
		t.Fatal(err)
	}
	before := canvasRelationshipFixtureSnapshot(t, path)
	history := countNativeArrangeHistory(t, path)
	tester.Key(0, ui.KeyBackspace)
	awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationships failed: stale layout revision")
	if !reflect.DeepEqual(before, canvasRelationshipFixtureSnapshot(t, path)) || !reflect.DeepEqual(before, d.workspace.Canvas.Layout) ||
		!slices.Equal(d.selectedCanvasEdges, targets) || d.workspace.Viewport != camera || countNativeArrangeHistory(t, path) != history {
		t.Fatal("stale batch partially removed an edge, changed history, or failed to reconcile the current graph")
	}
}

func seedCanvasBatchUnlinkFixture(t *testing.T) (nativeArrangeFixture, service.Viewport, []int64, service.RelationshipInfo) {
	t.Helper()
	fixture, camera := seedCanvasMultiEdgeFixture(t)
	api := &service.ImageService{}
	a, b, c := fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]
	// Separate the two selected curves from the unselected direct edge.
	if err := api.SetPosition(fixture.path, b, 320, 250); err != nil {
		t.Fatal(err)
	}
	if err := api.LinkSource(fixture.path, a, c); err != nil {
		t.Fatal(err)
	}
	base := canvasRelationshipFixtureSnapshot(t, fixture.path)
	var targets []int64
	var survivor service.RelationshipInfo
	for _, edge := range base.Relationships {
		if edge.SourceImageID == a && edge.DerivedImageID == c {
			survivor = edge
		} else {
			targets = append(targets, edge.ID)
		}
	}
	if len(targets) != 2 || survivor.ID == 0 {
		t.Fatalf("fixture lacks three distinct relationships: %+v", base.Relationships)
	}
	return fixture, camera, targets, survivor
}
