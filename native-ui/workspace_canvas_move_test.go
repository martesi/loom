package nativeui

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasEditMoveSelectionUndoRedo(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	vp := service.Viewport{X: 9, Y: 11, Zoom: 1.5}
	d.changeCamera(vp)
	api := &service.ImageService{}
	awaitCurrentCamera(t, d, dispatch, tester, api, vp)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	b := canvasPointerCard(t, tester, fixture, "b.png", false)
	c := canvasPointerCard(t, tester, fixture, "c.png", false)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}

	p := ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2}
	tester.ClickAt(ui.Point{X: p.X, Y: p.Y})
	testerClickAtWith(tester, ui.Shift, ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tester.Press(ui.Point{X: p.X, Y: p.Y}, 0)
	tester.MoveTo(ui.Point{X: p.X + 6, Y: p.Y + 3}) // XYDrag takes the grab offset on this move.
	if got := canvasPointerCard(t, tester, fixture, "a.png", true); got != a {
		t.Fatalf("threshold move changed the card: got %+v, want %+v", got, a)
	}
	tester.MoveTo(ui.Point{X: p.X + 66, Y: p.Y + 33})
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 60, 30)
	checkMovedCanvasCard(t, tester, fixture, "b.png", true, b, 60, 30)
	checkMovedCanvasCard(t, tester, fixture, "c.png", false, c, 0, 0)
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 0, 0)
	tester.Release(ui.Point{X: p.X + 66, Y: p.Y + 33})
	tester.Frame()
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 60, 30)
	checkMovedCanvasCard(t, tester, fixture, "b.png", true, b, 60, 30)
	checkMovedCanvasCard(t, tester, fixture, "c.png", false, c, 0, 0)
	awaitCanvasEdit(t, d, dispatch, tester, "Move images complete.")
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 40, 20)
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 60, 30)

	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Undo complete.")
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 0, 0)
	checkMovedCanvasCard(t, tester, fixture, "b.png", true, b, 0, 0)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatch, tester, "Redo complete.")
	assertCanvasMovePositions(t, api, fixture.path, ids, before, 40, 20)

	reopened, _, window := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	if d.workspace.Viewport != vp || reopened.workspace.Viewport != vp {
		t.Fatalf("geometry or history moved the camera: live=%+v reopened=%+v", d.workspace.Viewport, reopened.workspace.Viewport)
	}
	checkMovedCanvasCard(t, window, fixture, "a.png", false, a, 60, 30)
}

func TestCanvasEditRejectsStaleRevisionAndReloads(t *testing.T) {
	d, dispatch, tester, fixture := openCanvasPointerFixture(t)
	assertUnrelatedState := seedUnrelatedCanvasEditState(t, fixture.path)
	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	c := canvasPointerCard(t, tester, fixture, "c.png", false)
	api := &service.ImageService{}
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	before, err := api.GetGeometry(fixture.path, ids)
	if err != nil {
		t.Fatal(err)
	}
	x, y := a.X+a.W/2, a.Y+a.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 5, Y: y})
	tester.MoveTo(ui.Point{X: x + 55, Y: y + 20})
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 50, 20)
	if err := api.SetPosition(fixture.path, ids[2], *before[2].X+25, *before[2].Y+10); err != nil {
		t.Fatal(err)
	}
	tester.Release(ui.Point{X: x + 55, Y: y + 20})
	tester.Frame()
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 50, 20)
	awaitCanvasEdit(t, d, dispatch, tester, "Move images failed: stale layout revision")
	assertUnrelatedState()
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 0, 0)
	checkMovedCanvasCard(t, tester, fixture, "c.png", false, c, 25, 10)

	// A rejected edit must not leave a stale scope or its preview in use.
	tester.Press(ui.Point{X: x, Y: y}, 0)
	tester.MoveTo(ui.Point{X: x + 5, Y: y})
	tester.MoveTo(ui.Point{X: x + 35, Y: y + 20})
	tester.CancelPress()
	checkMovedCanvasCard(t, tester, fixture, "a.png", true, a, 0, 0)
	if d.arrangeCommandID != 0 {
		t.Fatal("cancel committed a geometry edit")
	}
}

func TestCanvasEditRelationshipModifierDragDoesNotWrite(t *testing.T) {
	for _, modifier := range []struct {
		name string
		key  ui.Modifiers
	}{{"Ctrl", ui.Ctrl}, {"Meta", ui.Super}} {
		t.Run(modifier.name, func(t *testing.T) {
			d, _, tester, fixture := openCanvasPointerFixture(t)
			api := &service.ImageService{}
			history := &service.UndoService{}
			ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
			before, err := api.GetGeometry(fixture.path, ids)
			if err != nil {
				t.Fatal(err)
			}
			beforeHistory, err := history.State(fixture.path)
			if err != nil {
				t.Fatal(err)
			}

			// The Tester cannot send a drag with modifiers. Use the same
			// pointer callback with the real root and its projected cards.
			var action func(surfaceInput, []displayedCanvasBox) bool
			adapter := ui.NewTester(func() {
				d.runOnUI(func() { action = d.canvasPointerActionOnUI() })
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
			}, float32(300), float32(300))
			adapter.Frame()
			w := d.workspace
			boxes := displayedCanvasBoxesForMode(w.Canvas.Images, w.Canvas.Relationships, w.Mode,
				w.Viewport, workspaceCanvasLayoutWidth(w, 0), workspaceCanvasGroupSpacing(w))
			found := false
			for _, box := range boxes {
				if box.item.ID != ids[0] {
					continue
				}
				found = true
				x, y := box.bounds.X+box.bounds.W/2, box.bounds.Y+box.bounds.H/2
				for _, event := range []surfaceInput{
					{Kind: ui.InputPointerDown, X: x, Y: y, Mods: modifier.key},
					{Kind: inputPointerMove, X: x + 6, Y: y + 3, Mods: modifier.key},
					{Kind: inputPointerMove, X: x + 66, Y: y + 33, Mods: modifier.key},
					{Kind: ui.InputPointerUp, X: x + 66, Y: y + 33, Mods: modifier.key},
				} {
					if !action(event, boxes) {
						t.Fatalf("Canvas did not handle modifier input: %+v", event)
					}
				}
				break
			}
			if !found {
				t.Fatal("first asset has no projected Canvas card")
			}
			if d.arrangeCommandID != 0 || d.selectedID != fixture.ids["a.png"] {
				t.Fatalf("modifier drag to the background did not leave only its source selected: command=%d selected=%d", d.arrangeCommandID, d.selectedID)
			}
			assertCanvasMovePositions(t, api, fixture.path, ids, before, 0, 0)
			afterHistory, err := history.State(fixture.path)
			if err != nil {
				t.Fatal(err)
			}
			if *afterHistory != *beforeHistory {
				t.Fatalf("modifier drag changed history: before=%+v after=%+v", beforeHistory, afterHistory)
			}

			tester.Frame() // Publish the source selection made by the held-event adapter.
			a := canvasPointerCard(t, tester, fixture, "a.png", true)
			testerClickAtWith(tester, modifier.key, ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
			canvasPointerCard(t, tester, fixture, "a.png", true)
			if d.arrangeCommandID != 0 {
				t.Fatal("modifier click queued a geometry edit")
			}
		})
	}
}

func awaitCanvasEdit(t *testing.T, d *Desktop, dispatch *queuedDispatcher, tester *ui.Tester, text string) {
	t.Helper()
	tester.Frame()
	id := d.arrangeCommandID
	if id == 0 {
		t.Fatalf("no Canvas command: want %q, got %q", text, d.arrangeStatus)
	}
	awaitCommand(t, d.owner, id)
	for attempts := 0; attempts < 4 && d.arrangeCommandID == id; attempts++ {
		awaitUpdate(t, dispatch)()
		tester.Frame()
	}
	if d.arrangeCommandID != 0 || !strings.HasPrefix(d.arrangeStatus, text) || tester.HasText(text) {
		t.Fatalf("want retained %q without a legacy status; pending=%d status=%q texts=%q", text, d.arrangeCommandID, d.arrangeStatus, tester.Texts())
	}
	if title, _, failed := strings.Cut(text, " failed: "); failed {
		reason := "The Canvas operation did not complete. Try again."
		if strings.Contains(text, "stale layout revision") {
			reason = "The layout changed. Review the Canvas and try again."
		} else if strings.Contains(text, "linking would create a cycle") {
			reason = "This relationship would create a cycle."
		}
		assertUnifiedActionFailure(t, d, tester, title+" failed", reason)
	}
}

func checkMovedCanvasCard(t *testing.T, tester *ui.Tester, fixture nativeArrangeFixture, name string, selected bool, before ui.Rect, dx, dy float32) {
	t.Helper()
	want := before
	want.X, want.Y = want.X+dx, want.Y+dy
	if got := canvasPointerCard(t, tester, fixture, name, selected); got != want {
		t.Fatalf("%s bounds got %+v, want %+v", name, got, want)
	}
}

func assertCanvasMovePositions(t *testing.T, api *service.ImageService, path string, ids []int64, before []service.GeometryUpdate, dx, dy float64) {
	t.Helper()
	rows, err := api.GetGeometry(path, ids)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		x, y := *before[i].X, *before[i].Y
		if i < 2 {
			x, y = x+dx, y+dy
		}
		if row.X == nil || row.Y == nil || *row.X != x || *row.Y != y {
			t.Fatalf("image %d position %+v, want (%v, %v)", row.ImageID, row, x, y)
		}
	}
}

func TestCanvasEditClickStillOpensLightbox(t *testing.T) {
	d, _, tester, fixture := openCanvasPointerFixture(t)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	x, y := card.X+card.W/2, card.Y+card.H/2
	tester.ClickCount(ui.Point{X: x, Y: y}, 2)
	if d.lightbox == nil || d.arrangeCommandID != 0 {
		t.Fatalf("double click should open preview without editing: preview=%v pending=%d", d.lightbox != nil, d.arrangeCommandID)
	}
}
