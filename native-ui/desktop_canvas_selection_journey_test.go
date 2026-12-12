package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCanvasEscapeAndPaletteClearActiveSelection(t *testing.T) {
	fixture, _ := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	assertClear := func() {
		t.Helper()
		if d.selectedID != 0 || len(d.selectedCanvasIDs) != 0 || len(d.selectedCanvasEdges) != 0 {
			t.Fatalf("remaining Canvas selection: image=%d others=%v edges=%v",
				d.selectedID, d.selectedCanvasIDs, d.selectedCanvasEdges)
		}
	}
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	tester.Key(0, ui.KeyEscape)
	assertClear()
	canvasPointerCard(t, tester, fixture, "a.png", false)

	tester.Advance(time.Second)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	testerClickAtWith(tester, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	tester.Key(0, ui.KeyEscape)
	assertClear()
	canvasPointerCard(t, tester, fixture, "b.png", false)

	snapshot := canvasRelationshipFixtureSnapshot(t, fixture.path)
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, snapshot.Relationships[0].ID, 0)
	if len(d.selectedCanvasEdges) != 1 {
		t.Fatal("fixture failed to select the relationship")
	}
	openPaletteCommand(t, tester, "clear selection")
	assertClear()
	if d.palette.Open || len(d.paletteRecentIDs) == 0 || d.paletteRecentIDs[0] != "clear-selection" {
		t.Fatalf("Clear selection was not executed: open=%t recents=%v", d.palette.Open, d.paletteRecentIDs)
	}
}
