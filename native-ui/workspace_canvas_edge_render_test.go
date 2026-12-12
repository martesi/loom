package nativeui

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCanvasRelationshipUsesReferenceActiveAndSelectedStroke(t *testing.T) {
	curve := canvasDrawnCurve{
		EdgeID: "1",
		Points: [4]canvasDrawnPoint{{20, 44}, {60, 44}, {100, 44}, {140, 44}},
	}
	var selected []int64
	var surface ui.Element
	tester := ui.NewTester(func() {
		c := ui.Current()
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Ref(&surface).Draw(func(p *ui.Painter, bounds ui.Rect) {
			drawCanvasEdges(p, bounds, []canvasDrawnCurve{curve}, selected, 1, c.Theme())
		})
	}, float32(160), float32(80))

	requireInk := func(want s.Color, message string) {
		t.Helper()
		pixel := tester.Image().RGBAAt(80, 44)
		if pixel.R != want.R || pixel.G != want.G || pixel.B != want.B {
			t.Fatalf("%s: pixel=%#v want %#v", message, pixel, want)
		}
	}
	requireInk(s.RGB(0, 103, 198), "unselected relationship should read as Wails blue")
	selected = []int64{1}
	surface.Repaint()
	tester.Frame()
	requireInk(ui.LightTheme().Text, "selected relationship should use dark ink")
}
