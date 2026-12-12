package nativeui

import (
	"reflect"
	"slices"
	"testing"
)

func TestNativePaletteRelationshipUsesExactEdgeAndCentersEndpoint(t *testing.T) {
	fixture, initial := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	host := committedCanvasBounds(t, tester)
	first, second := before.Relationships[0], before.Relationships[1]
	for _, route := range []struct {
		edge        int64
		query, name string
	}{
		{second.ID, "go to derived", "c.png"},
		{first.ID, "go to source", "a.png"},
	} {
		clickCanvasEdgeWithModifiers(t, d, tester, recorder, route.edge, 0)
		tester.Frame()
		if !slices.Equal(d.selectedCanvasEdges, []int64{route.edge}) {
			t.Fatalf("fixture did not select the exact edge: %v", d.selectedCanvasEdges)
		}
		openPaletteCommand(t, tester, route.query)
		if d.palette.Open || d.selectedID != fixture.ids[route.name] || d.canvasDrawers.assetsVisible {
			t.Fatalf("command %q did not navigate from edge %d to %q on Canvas", route.query, route.edge, route.name)
		}
		card := canvasPointerCard(t, tester, fixture, route.name, true)
		if !nativePointMatches(canvasDrawnPoint{X: card.X + card.W/2, Y: card.Y + card.H/2},
			canvasDrawnPoint{X: host.X + host.W/2, Y: host.Y + host.H/2}) || d.workspace.Viewport.Zoom != initial.Zoom {
			t.Fatalf("endpoint not centered at existing zoom: card=%+v viewport=%+v canvas=%+v", card, d.workspace.Viewport, host)
		}
	}
	// With an image rather than an edge selected, Wails uses the first
	// incident edge in repository order for both directions.
	clickCanvasAsset(t, tester, d, fixture.ids["b.png"], "b.png")
	openPaletteCommand(t, tester, "go to derived")
	if d.palette.Open || d.selectedID != first.DerivedImageID {
		t.Fatal("image navigation did not use the first incident relationship")
	}
	if after := canvasRelationshipFixtureSnapshot(t, fixture.path); !reflect.DeepEqual(before, after) {
		t.Fatalf("relationship navigation changed the graph or geometry: before=%+v after=%+v", before, after)
	}
}
