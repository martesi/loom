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

func TestCanvasEdgePaintCullsOnlyOutsidePaddedControlHull(t *testing.T) {
	host := ui.Rect{X: 250, Y: 150, W: 160, H: 100}
	for _, tc := range []struct {
		name   string
		points [4]canvasDrawnPoint
		want   bool
	}{
		{"left", [4]canvasDrawnPoint{{-200, 50}, {-140, 50}, {-100, 50}, {-20, 50}}, false},
		{"right", [4]canvasDrawnPoint{{180, 50}, {190, 50}, {230, 50}, {270, 50}}, false},
		{"above", [4]canvasDrawnPoint{{10, -20}, {20, -20}, {60, -20}, {70, -20}}, false},
		{"below", [4]canvasDrawnPoint{{10, 120}, {20, 120}, {60, 120}, {70, 120}}, false},
		{"crossing", [4]canvasDrawnPoint{{-500, 50}, {0, 50}, {0, 50}, {500, 50}}, true},
		// Both ends miss even the padded view, but x(t=0.055) is inside.
		{"backward", [4]canvasDrawnPoint{{-18, 40}, {232, 40}, {-1868, 70}, {-1618, 70}}, true},
		{"arrow only", [4]canvasDrawnPoint{{10, -6}, {20, -6}, {60, -6}, {70, -6}}, true},
	} {
		if got := canvasEdgeMayPaint(tc.points, host, 3, 2); got != tc.want {
			t.Errorf("%s: may paint = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCanvasEdgePaintKeepsClippedSelectedArrowAndCrossing(t *testing.T) {
	// Both ends of the crossing are offscreen. For the other edge only
	// the bottom of the wider selected arrow reaches into the host.
	curves := []canvasDrawnCurve{
		{EdgeID: "1", Points: [4]canvasDrawnPoint{{-80, 45}, {80, 45}, {80, 45}, {240, 45}}},
		{EdgeID: "2", Points: [4]canvasDrawnPoint{{10, -6}, {65, -6}, {65, -6}, {120, -6}}},
	}
	var host ui.Rect
	tester := ui.NewTester(func() {
		c := ui.Current()
		ui.Box().Style(s.Width(160), s.Height(100), s.Margin(20, 32), s.Background(s.RGB(255, 255, 255))).Draw(func(p *ui.Painter, b ui.Rect) {
			host = b
			drawCanvasEdges(p, b, curves, []int64{2}, 1, c.Theme())
		})
	}, 240, 150)
	img := tester.Image()
	if host.X == 0 || host.Y == 0 {
		t.Fatalf("fixture needs an inset host, got %+v", host)
	}
	x, y := int(host.X), int(host.Y)
	if pixel := img.RGBAAt(x+80, y+45); pixel.R != 0 || pixel.G != 103 || pixel.B != 198 {
		t.Fatalf("lost crossing between offscreen endpoints: %v", pixel)
	}
	if pixel := img.RGBAAt(x+111, y); pixel.R > 180 || pixel.G > 180 || pixel.B > 180 {
		t.Fatalf("clipped selected arrow disappeared: %v", pixel)
	}
}
