package nativeui

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func seedCanvasMultiEdgeFixture(t *testing.T) (nativeArrangeFixture, service.Viewport) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Canvas edge keys", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 110, Height: 85}, {ID: "c", Width: 120, Height: 95}},
		Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b", PairingOrder: 1},
			{ID: "bc", Source: "b", Target: "c", PairingOrder: 2},
		},
	}, nativeArrangeFixtureOptions{})
	path := fixture.path
	api := &service.ImageService{}
	if err := (&service.SettingsService{}).Set(path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	camera := service.Viewport{X: 18, Y: 12, Zoom: 1.1}
	if err := api.SetViewport(path, camera); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"a.png", "b.png", "c.png"} {
		if err := api.SetPosition(path, fixture.ids[name], 40+280*float64(i), 60+80*float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	return fixture, camera
}

func TestCanvasEdgeDeleteKeysUnlinkOnlySelectedRelationship(t *testing.T) {
	fixture, camera := seedCanvasMultiEdgeFixture(t)
	path := fixture.path
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, path, 1440, 960, recorder)
	original := canvasRelationshipFixtureSnapshot(t, path)
	history := countNativeArrangeHistory(t, path)
	unchanged := func(reason string) {
		t.Helper()
		if d.arrangeCommandID != 0 || d.trashConfirmation != nil ||
			!reflect.DeepEqual(canvasRelationshipFixtureSnapshot(t, path), original) || countNativeArrangeHistory(t, path) != history {
			t.Fatalf("%s wrote graph, geometry, lifecycle, or history", reason)
		}
	}
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	tester.Key(0, ui.KeyDelete)
	tester.Key(0, ui.KeyBackspace)
	unchanged("image-only selection")
	if d.selectedID != fixture.ids["a.png"] {
		t.Fatal("delete keys changed the selected Canvas image")
	}

	selected, survivor := original.Relationships[0], original.Relationships[1]
	selectPaintedRelationship(t, d, tester, recorder, selected.ID)
	if edge, found := tester.AccessByRole(ui.RoleButton, "Relationship: a.png to b.png"); !found || !edge.Focused {
		t.Fatal("clicking the rendered edge did not focus its relationship")
	}
	tester.Key(ui.Shift, ui.KeyDelete)
	tester.KeyRepeat(0, ui.KeyDelete)
	unchanged("modified or repeated key")
	tester.Key(ui.Cmd, ui.KeyK)
	if !d.palette.Open {
		t.Fatal("command palette did not capture focus")
	}
	tester.Key(0, ui.KeyBackspace)
	tester.Key(0, ui.KeyDelete)
	unchanged("command palette focus")
	tester.Key(0, ui.KeyEscape)

	for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
		selectPaintedRelationship(t, d, tester, recorder, selected.ID)
		tester.Key(0, key)
		awaitCanvasEdit(t, d, dispatcher, tester, "Unlink relationship complete.")
		checkCanvasRelationshipState(t, d, path, original, []service.RelationshipInfo{survivor}, camera)
		if got := countNativeArrangeHistory(t, path); got != history+1 || len(d.selectedCanvasEdges) != 0 {
			t.Fatalf("unlink should add one history entry and clear the removed edge: history=%d selected=%v", got, d.selectedCanvasEdges)
		}
		clickCanvasRelationshipUndo(t, d, dispatcher, tester)
		checkCanvasRelationshipState(t, d, path, original, original.Relationships, camera)
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Redo complete.")
	checkCanvasRelationshipState(t, d, path, original, []service.RelationshipInfo{survivor}, camera)
}
