package nativeui

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNearestCanvasEdgeUsesCubicAndClosestStroke(t *testing.T) {
	curved := canvasDrawnCurve{
		EdgeID: "1",
		Points: [4]canvasDrawnPoint{{X: 0, Y: 10}, {X: 60, Y: 100}, {X: 140, Y: 100}, {X: 200, Y: 10}},
	}
	mid := nativeBezierPoint(curved.Points, 0.5)
	if got := nearestCanvasEdge([]canvasDrawnCurve{curved}, ui.Point{X: mid.X, Y: mid.Y}, 1); got != 1 {
		t.Fatalf("curved midpoint hit %d; want 1", got)
	}
	if got := nearestCanvasEdge([]canvasDrawnCurve{curved}, ui.Point{X: 100, Y: 10}, 1); got != 0 {
		t.Fatalf("straight chord hit %d; want no edge", got)
	}
	horizontal := func(id string, y float32) canvasDrawnCurve {
		return canvasDrawnCurve{EdgeID: id, Points: [4]canvasDrawnPoint{{X: 0, Y: y}, {X: 50, Y: y}, {X: 150, Y: y}, {X: 200, Y: y}}}
	}
	curves := []canvasDrawnCurve{horizontal("2", 50), horizontal("3", 56)}
	if got := nearestCanvasEdge(curves, ui.Point{X: 100, Y: 51}, 1); got != 2 {
		t.Fatalf("nearer earlier-painted edge lost: got %d, want 2", got)
	}
	if got := nearestCanvasEdge(curves, ui.Point{X: 100, Y: 53}, 1); got != 3 {
		t.Fatalf("equal-distance edge should use paint order: got %d, want 3", got)
	}
	if got := nearestCanvasEdge(curves, ui.Point{X: 100, Y: 43}, 0.5); got != 0 {
		t.Fatalf("hit tolerance did not scale down with zoom: got %d", got)
	}
}

func seedCanvasEdgeSelectionFixture(t *testing.T) (nativeArrangeFixture, service.Viewport) {
	t.Helper()
	fixture := seedNativeArrangeFixture(t, "Native Canvas Relationship", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 110, Height: 85}},
		Edges: []chronolayout.Edge{{ID: "ab", Source: "a", Target: "b"}},
	}, nativeArrangeFixtureOptions{})
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	api := &service.ImageService{}
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	origin := service.Viewport{X: 20, Y: 15, Zoom: 1.25}
	if err := api.SetViewport(fixture.path, origin); err != nil {
		t.Fatal(err)
	}
	x1, y1, x2, y2, w, h := float64(40), float64(50), float64(360), float64(200), float64(100), float64(90)
	if err := api.SetGeometry(fixture.path, []service.GeometryUpdate{
		{ImageID: ids[0], X: &x1, Y: &y1, W: &w, H: &h},
		{ImageID: ids[1], X: &x2, Y: &y2, W: &w, H: &h},
	}); err != nil {
		t.Fatal(err)
	}
	return fixture, origin
}

func TestCanvasSelectsRenderedRelationshipAndNavigatesToEndpoints(t *testing.T) {
	fixture, origin := seedCanvasEdgeSelectionFixture(t)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	api := &service.ImageService{}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	recorder := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	canvasPointerCard(t, tester, fixture, "a.png", true)

	selectEdge := func() canvasDrawnPoint {
		t.Helper()
		tester.Advance(time.Second)
		curves := recorder.snapshot()
		if len(curves) != 1 {
			t.Fatalf("rendered Canvas edges = %+v, want one", curves)
		}
		id, err := strconv.ParseInt(curves[0].EdgeID, 10, 64)
		if err != nil || id <= 0 {
			t.Fatalf("rendered edge ID %q: %v", curves[0].EdgeID, err)
		}
		point := nativeBezierPoint(curves[0].Points, 0.5)
		beforePaint := tester.Image()
		tester.ClickAt(ui.Point{X: point.X, Y: point.Y})
		tester.Frame()
		if desktop.singleCanvasEdgeIDOnUI() != id || desktop.selectedID != 0 || len(desktop.selectedCanvasIDs) != 0 {
			t.Fatalf("midpoint should select only the rendered edge: edges=%v asset=%d others=%v", desktop.selectedCanvasEdges, desktop.selectedID, desktop.selectedCanvasIDs)
		}
		afterPaint := tester.Image()
		pixelChanged := false
		for y := int(point.Y) - 2; y <= int(point.Y)+2; y++ {
			for x := int(point.X) - 2; x <= int(point.X)+2; x++ {
				pixelChanged = pixelChanged || beforePaint.RGBAAt(x, y) != afterPaint.RGBAAt(x, y)
			}
		}
		if !pixelChanged {
			t.Fatal("selecting the edge did not change the painted stroke")
		}
		return point
	}

	selectEdge()
	// Node paint covers the hit stroke at its anchor, so a click inside the
	// source card must still select the card, not the edge under it.
	tester.Advance(time.Second)
	card = canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W - 2, Y: card.Y + card.H/2})
	if len(desktop.selectedCanvasEdges) != 0 {
		t.Fatal("a card click retained the edge selection")
	}
	canvasPointerCard(t, tester, fixture, "a.png", true)

	midpoint := selectEdge()
	tester.Advance(time.Second)
	target := canvasPointerCard(t, tester, fixture, "b.png", false)
	tester.Press(ui.Point{X: midpoint.X, Y: midpoint.Y}, 0)
	tester.MoveTo(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H/2})
	tester.Frame()
	if tester.HasText("1 relationship") {
		t.Fatal("edge feedback stayed visible during the marquee preview")
	}
	tester.Release(ui.Point{X: target.X + target.W/2, Y: target.Y + target.H/2})
	canvasPointerCard(t, tester, fixture, "b.png", true)
	if len(desktop.selectedCanvasEdges) != 0 {
		t.Fatal("drag from an edge did not commit the marquee card selection")
	}

	selectEdge()
	host := committedCanvasBounds(t, tester)
	tester.ClickAt(ui.Point{X: host.X + 5, Y: host.Y + host.H - 10})
	if len(desktop.selectedCanvasEdges) != 0 || tester.HasText("1 relationship") {
		t.Fatal("blank canvas click did not clear edge selection")
	}

	selectEdge()
	host = committedCanvasBounds(t, tester)
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if !tester.HasText("1 relationship") {
		t.Fatal("opened Inspector did not show the painted edge selection")
	}
	if err := tester.Click("Go to derived"); err != nil {
		t.Fatal(err)
	}
	derived := before[1]
	want := service.Viewport{
		X:    float64(host.W)/2 - (*derived.X+*derived.W/2)*origin.Zoom,
		Y:    float64(host.H)/2 - (*derived.Y+*derived.H/2)*origin.Zoom,
		Zoom: origin.Zoom,
	}
	awaitCurrentCamera(t, desktop, dispatcher, tester, api, want)
	if desktop.page != canvasPage || len(desktop.selectedCanvasEdges) != 0 || desktop.selectedID != ids[1] {
		t.Fatalf("endpoint navigation left Canvas or selected the wrong item: page=%v asset=%d edges=%v", desktop.page, desktop.selectedID, desktop.selectedCanvasEdges)
	}
	centered := canvasPointerCard(t, tester, fixture, "b.png", true)
	if !nativePointMatches(canvasDrawnPoint{X: centered.X + centered.W/2, Y: centered.Y + centered.H/2},
		canvasDrawnPoint{X: host.X + host.W/2, Y: host.Y + host.H/2}) {
		t.Fatalf("derived endpoint is not centered: card=%+v host=%+v", centered, host)
	}
	after, err := api.GetGeometry(fixture.path, ids)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("selection and navigation changed stored geometry: before=%+v after=%+v err=%v", before, after, err)
	}
}

func TestCanvasSelectsRenderedRelationshipAfterBatchedWheelBeforeRepaint(t *testing.T) {
	fixture, origin := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	host := committedCanvasBounds(t, tester)
	curves := recorder.snapshot()
	if len(curves) != 1 {
		t.Fatalf("rendered Canvas edges = %+v, want one", curves)
	}
	edgeID, err := strconv.ParseInt(curves[0].EdgeID, 10, 64)
	if err != nil || edgeID <= 0 {
		t.Fatalf("rendered edge ID %q: %v", curves[0].EdgeID, err)
	}
	point := nativeBezierPoint(curves[0].Points, 0.5)
	w := desktop.workspace
	boxes := displayedCanvasBoxesForMode(w.Canvas.Images, w.Canvas.Relationships, w.Mode, origin,
		workspaceCanvasLayoutWidth(w, float64(host.W)/origin.Zoom), workspaceCanvasGroupSpacing(w))

	// Tester settles a new frame after each public input method. Call one
	// mounted fixture's input callback directly to keep geometry on one frame.
	var action func(surfaceInput, []displayedCanvasBox) bool
	adapter := ui.NewTester(func() {
		desktop.runOnUI(func() { action = desktop.canvasPointerActionOnUI() })
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	}, float32(300), float32(300))
	adapter.Frame()

	x, y := point.X-host.X, point.Y-host.Y
	const delta = 160
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	wheel := surfaceInput{Kind: inputScroll, X: x, Y: y, DY: delta}
	if !action(wheel, boxes) || !action(wheel, boxes) {
		t.Fatal("one Canvas callback did not accept both wheel events")
	}
	want := origin
	want.Y -= delta
	if desktop.workspace.Viewport != want {
		t.Fatalf("batched wheel lost a delta: viewport=%+v want=%+v", desktop.workspace.Viewport, want)
	}
	click := func(y float32) {
		t.Helper()
		event := surfaceInput{Kind: ui.InputPointerDown, X: x, Y: y}
		if !action(event, boxes) {
			t.Fatal("Canvas did not capture the click")
		}
		event.Kind = ui.InputPointerUp
		if !action(event, boxes) {
			t.Fatal("Canvas did not release the click")
		}
	}
	// The next camera projects the midpoint off its old stroke. Before
	// repaint, the next stroke is not clickable, and the old one still is.
	click(y - delta)
	if len(desktop.selectedCanvasEdges) != 0 {
		t.Fatalf("unpainted relationship selected: %v", desktop.selectedCanvasEdges)
	}
	click(y)
	if desktop.singleCanvasEdgeIDOnUI() != edgeID || desktop.selectedID != 0 {
		t.Fatalf("painted relationship not selected: edges=%v asset=%d", desktop.selectedCanvasEdges, desktop.selectedID)
	}
	awaitCurrentCamera(t, desktop, dispatcher, tester, &service.ImageService{}, want)
	tester.Key(ui.Cmd, ui.KeyI)
	tester.Frame()
	if !tester.HasText("1 relationship") {
		t.Fatal("painted relationship has no selection feedback")
	}
}

// A modal opens before MyGo releases Canvas's existing pointer capture.
func TestCanvasEdgeReleaseCannotChangeSelectionBehindInspector(t *testing.T) {
	fixture, _ := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	curves := recorder.snapshot()
	if len(curves) != 1 {
		t.Fatalf("rendered Canvas edges = %+v, want one", curves)
	}
	point := nativeBezierPoint(curves[0].Points, 0.5)
	tester.Press(ui.Point{X: point.X, Y: point.Y}, 0)
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, desktop, dispatcher, tester)
	tester.Release(ui.Point{X: point.X, Y: point.Y})
	if len(desktop.selectedCanvasEdges) != 0 || desktop.selectedID != fixture.ids["a.png"] {
		t.Fatalf("Canvas changed behind Inspector: edges=%v asset=%d", desktop.selectedCanvasEdges, desktop.selectedID)
	}
	if _, found := tester.AccessByRole(ui.RoleRegion, "Inspector drawer"); !found {
		t.Fatal("captured Canvas release dismissed Inspector")
	}
}

func TestCanvasResizeGripTakesPriorityOverEdgeAndStopsBehindInspector(t *testing.T) {
	fixture, viewport := seedCanvasEdgeSelectionFixture(t)
	recorder := &canvasCurveRecorder{}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	ids := []int64{fixture.ids["a.png"]}
	api := &service.ImageService{}
	before := readCanvasResizeGeometry(t, api, fixture.path, ids)

	grip := ui.Point{X: card.X + card.W + 0.25, Y: card.Y + card.H/2}
	if nearestCanvasEdge(recorder.snapshot(), grip, viewport.Zoom) == 0 {
		t.Fatal("fixture grip does not overlap the painted edge's hit stroke")
	}
	tester.Press(ui.Point{X: grip.X, Y: grip.Y}, 0)
	tester.MoveTo(ui.Point{X: grip.X + 30, Y: grip.Y})
	if got := canvasPointerCard(t, tester, fixture, "a.png", true); got.W != card.W+30 || len(d.selectedCanvasEdges) != 0 {
		t.Fatalf("painted edge intercepted the resize grip: width=%v selected edges=%v", got.W, d.selectedCanvasEdges)
	}
	tester.Key(ui.Cmd, ui.KeyI)
	awaitInspectorReady(t, d, dispatcher, tester)
	tester.Release(ui.Point{X: grip.X + 30, Y: grip.Y})
	got := readCanvasResizeGeometry(t, api, fixture.path, ids)
	checkResizeRectangle(t, got[0], *before[0].X, *before[0].Y, *before[0].W, *before[0].H)
	if d.arrangeCommandID != 0 || len(d.selectedCanvasEdges) != 0 || d.inspector == nil {
		t.Fatalf("stale resize release changed modal state: pending=%d edges=%v inspector=%v", d.arrangeCommandID, d.selectedCanvasEdges, d.inspector != nil)
	}
}
