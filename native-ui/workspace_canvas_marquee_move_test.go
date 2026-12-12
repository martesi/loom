package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasEditDragsMarqueeGroupByTheGap(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	c := canvasPointerCard(t, tester, fixture, "c.png", false)
	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	viewport := d.workspace.Viewport
	history := countNativeArrangeHistory(t, fixture.path)

	// Partially intersect the first and second cards without including the third.
	x0, y0 := a.X-8, a.Y+a.H/2
	x1, y1 := b.X+b.W/2, b.Y+b.H/2+12
	tester.Press(ui.Point{X: x0, Y: y0}, 0)
	tester.MoveTo(ui.Point{X: x1, Y: y1})
	tester.Release(ui.Point{X: x1, Y: y1})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	canvasPointerCard(t, tester, fixture, "c.png", false)
	if d.canvasMarquee == nil {
		t.Fatal("the mounted marquee did not retain a group")
	}

	// This point is inside the group rectangle but outside both cards.
	x := (a.X + a.W + b.X) / 2
	y := (a.Y + a.H/2 + b.Y + b.H/2) / 2
	if x <= a.X+a.W || x >= b.X {
		t.Fatalf("fixture has no horizontal gap: a=%+v b=%+v", a, b)
	}
	tester.Advance(time.Second)
	tester.ClickAt(ui.Point{X: x, Y: y})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	canvasPointerCard(t, tester, fixture, "b.png", true)
	tester.Advance(time.Second)
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 6, Y: y + 3})
	tester.MoveTo(ui.Point{X: x + 26, Y: y + 13})
	tester.CancelPress()
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 0, 0)
	checkMovedCanvasCard(t, tester, fixture, "b.png", true, b, 0, 0)
	if d.arrangeCommandID != 0 || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("a canceled group drag committed a move")
	}
	tester.Advance(time.Second)
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 6, Y: y + 3})
	tester.MoveTo(ui.Point{X: x + 66, Y: y + 33})
	if d.canvasPointer.move == nil {
		t.Fatal("drag inside the selected group started a new marquee instead of moving the group")
	}
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 60, 30)
	checkMovedCanvasCard(t, tester, fixture, "b.png", true, b, 60, 30)
	checkMovedCanvasCard(t, tester, fixture, "c.png", false, c, 0, 0)
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 0, 0)
	tester.Release(ui.Point{X: x + 66, Y: y + 33})
	awaitCanvasEdit(t, d, dispatch, tester, "Move images complete.")
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 60, 30)
	if countNativeArrangeHistory(t, fixture.path) != history+1 || d.workspace.Viewport != viewport || d.canvasMarquee == nil {
		t.Fatal("moving the group changed the camera or selection, or did not create one history entry")
	}

	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Undo complete.")
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 0, 0)
}
