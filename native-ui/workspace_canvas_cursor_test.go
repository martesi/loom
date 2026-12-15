package nativeui

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCanvasCursorFollowsPointerOwnership(t *testing.T) {
	for _, size := range [][2]int{{680, 480}, {1200, 800}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			fixture, _ := seedCanvasEdgeSelectionFixture(t)
			desktop, dispatch, window := openNativeArrangeJourney(t, fixture.path, size[0], size[1])
			expect := func(label string, want s.CursorShape) {
				t.Helper()
				window.Frame()
				if got := window.Cursor(); got != want {
					t.Fatalf("%s cursor = %v, want %v", label, got, want)
				}
			}
			a := canvasPointerCard(t, window, fixture, "a.png", false)
			b := canvasPointerCard(t, window, fixture, "b.png", false)
			outside := ui.Point{X: float32(size[0] - 80), Y: float32(size[1] - 120)}
			window.MoveTo(outside)
			expect("Edit empty", s.CursorDefault)
			window.MoveTo(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
			expect("Edit card", s.CursorGrab)
			preview, ok := window.AccessNamed(fmt.Sprintf("Open image preview · %d", fixture.ids["a.png"]))
			if !ok {
				t.Fatal("hover Preview control is missing")
			}
			window.MoveTo(ui.Point{X: preview.Bounds.X + preview.Bounds.W/2, Y: preview.Bounds.Y + preview.Bounds.H/2})
			expect("Preview", s.CursorPointer)

			window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
			if err := window.Click("Start link"); err != nil {
				t.Fatal(err)
			}
			window.MoveTo(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
			expect("pending link anchor", s.CursorNotAllowed)
			window.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			expect("pending link card", s.CursorPointer)
			window.MoveTo(outside)
			expect("pending link empty", s.CursorCrosshair)
			window.Key(0, ui.KeyEscape)
			window.ClickAt(outside)
			expect("Edit empty after link dismissal", s.CursorDefault)

			if a.X+a.W >= b.X {
				t.Fatalf("fixture needs a transparent group gap: a=%+v b=%+v", a, b)
			}
			start := ui.Point{X: a.X - 8, Y: a.Y + a.H/2}
			end := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2 + 12}
			window.Press(start, 0)
			window.MoveTo(end)
			window.Release(end)
			canvasPointerCard(t, window, fixture, "a.png", true)
			canvasPointerCard(t, window, fixture, "b.png", true)
			gap := ui.Point{X: (a.X + a.W + b.X) / 2, Y: a.Y + a.H/2}
			window.MoveTo(gap)
			expect("retained group gap", s.CursorGrab)
			window.ClickAt(gap)
			canvasPointerCard(t, window, fixture, "a.png", true)
			canvasPointerCard(t, window, fixture, "b.png", true)
			window.RightClickAt(gap)
			requireCanvasMenuItem(t, window, "Auto-arrange selection")
			window.Key(0, ui.KeyEscape)
			assertCanvasMenuClosed(t, desktop, window)

			window.Press(gap, 0)
			window.MoveTo(ui.Point{X: gap.X + 12, Y: gap.Y + 7})
			expect("group drag", s.CursorGrabbing)
			window.SetFocused(false)
			window.SetFocused(true)
			window.MoveTo(outside)
			expect("outside group after cancel", s.CursorDefault)

			clickNativeCanvasMode(t, desktop, dispatch, window, string(workspaceToolbarView))
			window.MoveTo(outside)
			expect("View empty", s.CursorDefault)
			window.ClickAt(outside)
			window.KeyPress(0, ui.KeySpace)
			expect("View Space held", s.CursorGrab)
			window.KeyRelease(0, ui.KeySpace)
			expect("View Space released", s.CursorDefault)
			window.PressButton(outside, 2, 1)
			expect("View middle pressed", s.CursorGrab)
			window.MoveTo(ui.Point{X: outside.X + 15, Y: outside.Y})
			expect("View pan", s.CursorGrabbing)
			window.ReleaseButton(outside, 2)
			expect("View after pan", s.CursorDefault)
			a = canvasPointerCard(t, window, fixture, "a.png", false)
			window.MoveTo(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
			expect("View card", s.CursorPointer)
		})
	}
}
