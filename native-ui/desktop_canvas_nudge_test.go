package nativeui

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestCanvasEditArrowNudgeMovesOnlySelectedCardsWithoutSaving(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	c := canvasPointerCard(t, window, fixture, "c.png", false)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	api := &service.ImageService{}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	window.Key(0, ui.KeyRight)
	window.KeyRepeat(0, ui.KeyRight)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 10, 0)
	checkMovedCanvasCard(t, window, fixture, "b.png", false, b, 0, 0)

	window.Advance(time.Second)
	testerClickAtWith(window, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	window.Key(ui.Shift, ui.KeyDown)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 10, 20)
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, 0, 20)

	focusMountedAssetButton(t, window, canvasAssetLabel(ids[2], "c.png"))
	window.Key(0, ui.KeyLeft)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 10, 20)
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, 0, 20)
	checkMovedCanvasCard(t, window, fixture, "c.png", false, c, 0, 0)

	window.Key(ui.Cmd, ui.KeyK)
	window.Type("abc")
	window.Key(0, ui.KeyHome)
	window.Key(0, ui.KeyRight)
	window.Type("X")
	if d.palette.Query != "aXbc" {
		t.Fatalf("Arrow did not stay in the editor: %q", d.palette.Query)
	}
	window.Key(0, ui.KeyEscape)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 10, 20)

	d.runOnUI(func() { d.changeCameraOnUI(service.Viewport{X: 45, Y: 65, Zoom: 2}) })
	window.Frame()
	atZoom := canvasPointerCard(t, window, fixture, "a.png", true)
	focusMountedAssetButton(t, window, canvasAssetLabel(ids[0], "a.png"))
	window.Key(0, ui.KeyUp)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, atZoom, 0, -10)

	after, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) || countNativeArrangeHistory(t, fixture.path) != history || d.arrangeCommandID != 0 {
		t.Fatal("keyboard nudge changed stored geometry or undo history")
	}
}

func TestCanvasEditArrowNudgeFeedsTheNextExplicitDrag(t *testing.T) {
	d, dispatcher, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	api := &service.ImageService{}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	window.Key(ui.Shift, ui.KeyRight)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 20, 0)

	drag := func(card ui.Rect, dx float32) {
		t.Helper()
		window.Advance(time.Second)
		x, y := card.X+card.W/2, card.Y+card.H/2
		window.Press(ui.Point{X: x, Y: y}, 0)
		window.MoveTo(ui.Point{X: x + 3, Y: y})
		window.MoveTo(ui.Point{X: x + 3 + dx, Y: y})
		window.Release(ui.Point{X: x + 3 + dx, Y: y})
		awaitCanvasEdit(t, d, dispatcher, window, "Move images complete.")
	}
	drag(b, 25)
	checkMovedCanvasCard(t, window, fixture, "a.png", false, a, 20, 0)
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, 25, 0)
	after, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after[0], before[0]) || *after[1].X != *before[1].X+25 {
		t.Fatalf("unrelated drag wrote a nudged card: %+v", after)
	}

	// Drag the first card from its visible pose back to its stored X. A
	// successful edit must clear its temporary offset even at that same X.
	nudged := canvasPointerCard(t, window, fixture, "a.png", false)
	drag(nudged, -20)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 0, 0)
	window.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, window, "Undo complete.")
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 20, 0)
}

func TestCanvasEditArrowNudgeFromMarquee(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	c := canvasPointerCard(t, window, fixture, "c.png", false)
	x0, y0 := a.X-8, a.Y+a.H/2
	x1, y1 := b.X+b.W/2, b.Y+b.H/2+12
	window.Press(ui.Point{X: x0, Y: y0}, 0)
	window.MoveTo(ui.Point{X: x1, Y: y1})
	window.Release(ui.Point{X: x1, Y: y1})
	if d.canvasMarquee == nil || !window.Focused("Canvas viewport") {
		t.Fatal("marquee did not retain keyboard focus")
	}
	window.Key(0, ui.KeyRight)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 5, 0)
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, 5, 0)
	focusMountedAssetButton(t, window, canvasAssetLabel(fixture.ids["c.png"], "c.png"))
	window.Key(0, ui.KeyRight)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 5, 0)
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, 5, 0)
	checkMovedCanvasCard(t, window, fixture, "c.png", false, c, 0, 0)
}

func TestCanvasEditArrowNudgeFeedsFitAndViewUndo(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Nudge Fit and mode history", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
		Edges: []chronolayout.Edge{{Source: "a", Target: "b"}},
	}, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	api := &service.ImageService{}
	if err := api.SetViewport(fixture.path, service.Viewport{X: 40, Y: 60, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	d, dispatcher, window := openNativeArrangeJourney(t, fixture.path, 1200, 800)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	getGeometry := func() []service.GeometryUpdate {
		t.Helper()
		rows, err := api.GetGeometry(fixture.path, ids)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	saved := getGeometry()
	history := countNativeArrangeHistory(t, fixture.path)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	for _, mods := range []ui.Modifiers{ui.Ctrl, ui.Alt, ui.Super, ui.Ctrl | ui.Shift} {
		window.Key(mods, ui.KeyRight)
	}
	for range 8 {
		window.Key(ui.Shift, ui.KeyRight)
	}
	const delta = 5 + 5 + 5 + 20 + 8*20
	checkMovedCanvasCard(t, window, fixture, "b.png", true, b, delta, 0)
	if !reflect.DeepEqual(getGeometry(), saved) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("nudge changed saved geometry or history")
	}

	bounds := committedCanvasBounds(t, window)
	viewportWidth, viewportHeight := float64(bounds.W), float64(bounds.H)
	boxes, err := displayedModeBoxes(d.workspace.Canvas.Layout, "edit", viewportWidth, workspaceCanvasGroupSpacing(d.workspace))
	if err != nil {
		t.Fatal(err)
	}
	targetID := strconv.FormatInt(ids[1], 10)
	for i := range boxes {
		if boxes[i].ID == targetID {
			boxes[i].X += delta
		}
	}
	want, err := fitViewportForBoxes(boxes, viewportWidth, viewportHeight)
	if err != nil {
		t.Fatal(err)
	}
	openPaletteCommand(t, window, "fit all")
	awaitCameraStatus(t, d, dispatcher, window, "Camera saved.")
	got, err := api.GetViewport(fixture.path)
	if err != nil || got == nil || *got != want {
		t.Fatalf("Fit All: got %+v, want %+v; %v", got, want, err)
	}
	if !reflect.DeepEqual(getGeometry(), saved) || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("Fit All changed image geometry or history")
	}

	clickNativeCanvasMode(t, d, dispatcher, window, "view")
	window.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, window, "Undo complete.")
	after := getGeometry()
	if d.workspace.Mode != "view" || after[1].X == nil || *after[1].X != *saved[1].X+delta ||
		after[0].X == nil || *after[0].X != *saved[0].X {
		t.Fatalf("undo should restore the displayed Edit pose while remaining in View: %+v; mode %s", after, d.workspace.Mode)
	}
}

func TestCanvasEditArrowNudgeFeedsWholeArrangeUndo(t *testing.T) {
	d, dispatcher, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	history := countNativeArrangeHistory(t, fixture.path)
	api := &service.ImageService{}
	getX := func() float64 {
		t.Helper()
		rows, err := api.GetGeometry(fixture.path, []int64{fixture.ids["a.png"]})
		if err != nil || len(rows) != 1 || rows[0].X == nil {
			t.Fatalf("read stored A geometry: %+v; %v", rows, err)
		}
		return *rows[0].X
	}
	saved := getX()
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	window.Key(ui.Shift, ui.KeyRight)
	checkMovedCanvasCard(t, window, fixture, "a.png", true, a, 20, 0)
	if getX() != saved || countNativeArrangeHistory(t, fixture.path) != history {
		t.Fatal("nudge created a repository change before Arrange")
	}
	openPaletteCommand(t, window, "auto-arrange canvas")
	awaitCanvasEdit(t, d, dispatcher, window, "Arrange complete.")
	if getX() == saved+20 || countNativeArrangeHistory(t, fixture.path) != history+1 {
		t.Fatal("Arrange must write its result as exactly one undo step")
	}
	window.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, window, "Undo complete.")
	if got := getX(); got != saved+20 {
		t.Fatalf("Undo of Arrange restored X=%v; want displayed X=%v", got, saved+20)
	}
}
