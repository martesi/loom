package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasConnectToolsUseDockAndKeyboard(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	recorder := &canvasCurveRecorder{}
	d.runOnUI(func() { d.canvasCurveObserver = recorder.record })
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	card := func(file string) {
		t.Helper()
		tester.Advance(time.Second)
		label := canvasAssetLabel(fixture.ids[file], file)
		node, found := tester.AccessByRole(ui.RoleButton, label)
		if !found {
			t.Fatalf("missing Canvas card %q", label)
		}
		tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
		tester.Frame()
	}
	assertEdge := func(source, derivative string) int64 {
		t.Helper()
		for _, edge := range canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships {
			if edge.SourceImageID == fixture.ids[source] && edge.DerivedImageID == fixture.ids[derivative] {
				return edge.ID
			}
		}
		t.Fatalf("missing saved relationship %s → %s", source, derivative)
		return 0
	}
	focusCard := func(file string) {
		t.Helper()
		label := canvasAssetLabel(fixture.ids[file], file)
		for range 60 {
			if node, found := tester.AccessByRole(ui.RoleButton, label); found && node.Focused {
				return
			}
			tester.Key(0, ui.KeyTab)
		}
		t.Fatalf("Tab did not reach %q", label)
	}
	cancel := func(anchor string) {
		t.Helper()
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if _, open := tester.AccessByRole(ui.RoleButton, "Exit · Esc"); open ||
			d.selectedID != fixture.ids[anchor] {
			t.Fatal("Escape should cancel only the connection tool and keep its anchor")
		}
	}

	card("a.png")
	before := committedCanvasBounds(t, tester)
	click("Connect derivative")
	if committedCanvasBounds(t, tester) != before {
		t.Fatal("entering the connect tool moved the Canvas")
	}
	if !tester.HasText("Connect source → derivative") {
		t.Fatal("derivative tool did not start from the Canvas control")
	}
	card("a.png")
	if d.arrangeCommandID != 0 || !tester.HasText("Link relationship failed: An image cannot be related to itself.") {
		t.Fatal("self-link was not rejected before the operation")
	}
	card("b.png")
	awaitCanvasEdit(t, d, dispatcher, tester, "Link relationship complete.")
	first := assertEdge("a.png", "b.png")
	cancel("a.png")

	card("c.png")
	tester.Key(0, ui.KeyS)
	if !tester.HasText("Connect source ← selected image") {
		t.Fatal("S did not start the source tool while the Canvas card owns focus")
	}
	focusCard("b.png")
	tester.Key(0, ui.KeyEnter)
	awaitCanvasEdit(t, d, dispatcher, tester, "Link relationship complete.")
	assertEdge("b.png", "c.png")
	cancel("c.png")

	focusCard("c.png")
	tester.Key(0, ui.KeyR)
	if !tester.HasText("Click a relationship to reverse it") {
		t.Fatal("R did not start the reverse tool")
	}
	clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, 0)
	awaitCanvasEdit(t, d, dispatcher, tester, "Reverse relationship complete.")
	assertEdge("b.png", "a.png")
	cancel("c.png")

	tester.Key(ui.Cmd, ui.KeyBackslash)
	tester.Frame()
	tester.Key(0, ui.KeyD)
	if !tester.HasText("Connect source → derivative") {
		t.Fatal("Focus Canvas hid the active connection tool")
	}
	if _, shown := tester.AccessByRole(ui.RoleToolbar, "Canvas connection tools"); shown {
		t.Fatal("Focus Canvas showed the regular connection toolbar")
	}
	cancel("c.png")
	click("Exit Focus Canvas")
	clickNativeCanvasMode(t, d, dispatcher, tester, string(workspaceToolbarView))
	if _, shown := tester.AccessByRole(ui.RoleToolbar, "Canvas connection tools"); shown {
		t.Fatal("View exposed Edit connection tools")
	}
}
