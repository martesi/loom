package nativeui

import (
	"reflect"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasEditResizeCornerUndoAndReopen(t *testing.T) {
	d, dispatch, window, fixture := openCanvasPointerFixture(t)
	api := &service.ImageService{}
	v := service.Viewport{X: 9, Y: 11, Zoom: 1.5}
	d.changeCamera(v)
	awaitCurrentCamera(t, d, dispatch, window, api, v)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	testerClickAtWith(window, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	before := readCanvasResizeGeometry(t, api, fixture.path, ids)

	window.MoveTo(ui.Point{X: a.X, Y: a.Y})
	if got := window.Cursor(); got != s.CursorResizeNWSE {
		t.Fatalf("top-left resize cursor = %v, want %v", got, s.CursorResizeNWSE)
	}
	window.Press(ui.Point{X: a.X, Y: a.Y}, 0)
	// Use fractional world deltas to exercise XYResizer's floor rule.
	// Expand horizontally while shrinking vertically below the minimum.
	window.MoveTo(ui.Point{X: a.X - 44.5, Y: a.Y + 60.5})
	want := ui.Rect{X: a.X - 45, Y: a.Y + 15, W: a.W + 45, H: 120}
	if got := canvasPointerCard(t, window, fixture, "a.png", true); got != want {
		t.Fatalf("resize preview = %+v, want %+v", got, want)
	}
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, 0, 0)
	if got := readCanvasResizeGeometry(t, api, fixture.path, ids); !reflect.DeepEqual(got, before) {
		t.Fatal("resize persisted before release")
	}
	window.Release(ui.Point{X: a.X - 44.5, Y: a.Y + 60.5})
	awaitCanvasEdit(t, d, dispatch, window, "Resize image complete.")
	after := readCanvasResizeGeometry(t, api, fixture.path, ids)
	checkResizeRectangle(t, after[0], *before[0].X-30, *before[0].Y+10, 130, 80)
	if !reflect.DeepEqual(after[1], before[1]) {
		t.Fatal("resizing one selected card changed another card")
	}
	window.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, window, "Undo complete.")
	if got := readCanvasResizeGeometry(t, api, fixture.path, ids); !reflect.DeepEqual(got, before) {
		t.Fatal("one undo did not restore the exact starting geometry")
	}
	window.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, window, "Redo complete.")

	reopened, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	if got := canvasPointerCard(t, tester, fixture, "a.png", false); got != want {
		t.Fatalf("reopened card = %+v, want %+v", got, want)
	}
	if reopened.workspace.Viewport != v || d.workspace.Viewport != v {
		t.Fatalf("resize or replay changed camera: live=%+v reopened=%+v", d.workspace.Viewport, reopened.workspace.Viewport)
	}
}

func TestCanvasEditResizeEdgeAndCancel(t *testing.T) {
	d, dispatch, window, fixture := openCanvasPointerFixture(t)
	api := &service.ImageService{}
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	ids := []int64{fixture.ids["b.png"]}
	rect := readCanvasResizeGeometry(t, api, fixture.path, ids)[0]
	x, y := b.X+b.W, b.Y+b.H/3
	window.MoveTo(ui.Point{X: x, Y: y})
	if got := window.Cursor(); got != s.CursorResizeEW {
		t.Fatalf("edge line cursor = %v, want %v", got, s.CursorResizeEW)
	}
	window.Press(ui.Point{X: x, Y: y}, 0)
	window.MoveTo(ui.Point{X: x - 40, Y: y + 40})
	if got := canvasPointerCard(t, window, fixture, "b.png", true); got.W != 100 || got.H != b.H || got.X != b.X || got.Y != b.Y {
		t.Fatalf("right edge should clamp only width: got %+v from %+v", got, b)
	}
	window.CancelPress()
	if got := canvasPointerCard(t, window, fixture, "b.png", true); got != b || d.arrangeCommandID != 0 {
		t.Fatalf("cancel did not restore outline without a command: got %+v pending=%d", got, d.arrangeCommandID)
	}
	window.Press(ui.Point{X: x, Y: y}, 0)
	window.MoveTo(ui.Point{X: x + 55, Y: y - 25})
	window.Release(ui.Point{X: x + 55, Y: y - 25})
	awaitCanvasEdit(t, d, dispatch, window, "Resize image complete.")
	after := readCanvasResizeGeometry(t, api, fixture.path, ids)[0]
	checkResizeRectangle(t, after, *rect.X, *rect.Y, *rect.W+55, *rect.H)
}

func readCanvasResizeGeometry(t *testing.T, api *service.ImageService, path string, ids []int64) []service.GeometryUpdate {
	t.Helper()
	rows, err := api.GetGeometry(path, ids)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func checkResizeRectangle(t *testing.T, row service.GeometryUpdate, x, y, w, h float64) {
	t.Helper()
	if row.X == nil || row.Y == nil || row.W == nil || row.H == nil ||
		*row.X != x || *row.Y != y || *row.W != w || *row.H != h {
		t.Fatalf("saved resize = %+v, want (%v,%v) × (%v,%v)", row, x, y, w, h)
	}
}

func TestCanvasEditExposedResizeControlsKeepModifierGestures(t *testing.T) {
	d, dispatch, window, fixture := openCanvasPointerFixture(t)
	viewport := service.Viewport{X: 60, Y: 80, Zoom: 1}
	d.changeCamera(viewport)
	awaitCurrentCamera(t, d, dispatch, window, &service.ImageService{}, viewport)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	// The bottom-right grip extends past both edges of the card.
	outerX, outerY := a.X+a.W+2, a.Y+a.H+2
	testerClickAtWith(window, ui.Ctrl, ui.Point{X: outerX, Y: outerY})
	canvasPointerCard(t, window, fixture, "a.png", true)
	testerClickAtWith(window, ui.Super, ui.Point{X: a.X - 2, Y: a.Y - 2})
	canvasPointerCard(t, window, fixture, "a.png", true)
	testerClickAtWith(window, ui.Shift, ui.Point{X: outerX, Y: outerY})
	canvasPointerCard(t, window, fixture, "a.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})

	// Tester exposes modified clicks but not a held modifier pointer press.
	// Send that sequence through the production host callback, including the
	// right and bottom lines' exposed halves and the exposed corner.
	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		d.runOnUI(func() { action = d.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()
	aID, bID := fixture.ids["a.png"], fixture.ids["b.png"]
	boxes := []displayedCanvasBox{
		{item: service.ImageInfo{ID: aID}, bounds: ui.Rect{X: 0, Y: 0, W: 100, H: 90}},
		{item: service.ImageInfo{ID: bID}, bounds: ui.Rect{X: 140, Y: 130, W: 30, H: 40}},
	}
	drag := func(start ui.Point, mods ui.Modifiers, cancel bool) {
		t.Helper()
		if !action(surfaceInput{Kind: ui.InputPointerDown, Mods: mods, X: start.X, Y: start.Y}, boxes) ||
			!action(surfaceInput{Kind: inputPointerMove, Mods: mods, X: 165, Y: 158}, boxes) {
			t.Fatalf("modified grip gesture was not routed: start=%+v mods=%v", start, mods)
		}
		if cancel && (!d.canvasPointer.linkStarted() || d.canvasPointer.linkTarget != bID || d.canvasPointer.marqueeStarted()) {
			t.Fatalf("modified grip was not a relationship drag: start=%+v mods=%v gesture=%+v", start, mods, d.canvasPointer)
		}
		if !action(surfaceInput{Kind: ui.InputPointerUp, Mods: mods, X: 165, Y: 158, Canceled: cancel}, boxes) {
			t.Fatal("modified grip capture did not receive release")
		}
	}
	for _, start := range []ui.Point{{X: 100.25, Y: 40}, {X: 45, Y: 90.25}, {X: 102, Y: 92}} {
		for _, mods := range []ui.Modifiers{ui.Ctrl, ui.Super} {
			// The exposed grip belongs to the card's link gesture, not a
			// pane marquee. Cancel before an otherwise valid drop.
			drag(start, mods, true)
			if d.selectedID != aID || len(d.selectedCanvasIDs) != 0 || d.arrangeCommandID != 0 {
				t.Fatalf("modified card gesture selected or changed geometry: start=%+v mods=%v primary=%d secondary=%v pending=%d",
					start, mods, d.selectedID, d.selectedCanvasIDs, d.arrangeCommandID)
			}
		}
	}
	drag(ui.Point{X: 102, Y: 92}, ui.Shift, false)
	if d.selectedID != aID || len(d.selectedCanvasIDs) != 1 || d.selectedCanvasIDs[0] != bID || d.arrangeCommandID != 0 {
		t.Fatalf("Shift grip drag did not extend selection: primary=%d secondary=%v pending=%d", d.selectedID, d.selectedCanvasIDs, d.arrangeCommandID)
	}
}
