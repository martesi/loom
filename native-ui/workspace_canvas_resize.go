package nativeui

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const canvasResizeMinWidth, canvasResizeMinHeight = 100, 80

type canvasResizeControl struct {
	rect   ui.Rect
	x, y   int // -1 moves the leading edge; 1 moves the trailing edge.
	cursor s.CursorShape
}

type canvasResize struct {
	control  canvasResizeControl
	expected service.GeometryUpdate
	before   chronolayout.Box
}

func canvasResizeControls(bounds ui.Rect, zoom float32) [8]canvasResizeControl {
	x0, y0, x1, y1 := bounds.X, bounds.Y, bounds.X+bounds.W, bounds.Y+bounds.H
	line := zoom              // React Flow scales a one-unit edge line with the board.
	grip := 10 * max(zoom, 1) // Corners autoscale to at least 10 display pixels.
	corner := func(x, y float32) ui.Rect {
		return ui.Rect{X: x - grip/2, Y: y - grip/2, W: grip, H: grip}
	}
	return [8]canvasResizeControl{
		{ui.Rect{X: x0, Y: y0 - line/2, W: bounds.W, H: line}, 0, -1, s.CursorResizeNS},
		{ui.Rect{X: x1 - line/2, Y: y0, W: line, H: bounds.H}, 1, 0, s.CursorResizeEW},
		{ui.Rect{X: x0, Y: y1 - line/2, W: bounds.W, H: line}, 0, 1, s.CursorResizeNS},
		{ui.Rect{X: x0 - line/2, Y: y0, W: line, H: bounds.H}, -1, 0, s.CursorResizeEW},
		{corner(x0, y0), -1, -1, s.CursorResizeNWSE},
		{corner(x1, y0), 1, -1, s.CursorResizeNESW},
		{corner(x0, y1), -1, 1, s.CursorResizeNESW},
		{corner(x1, y1), 1, 1, s.CursorResizeNWSE},
	}
}

func drawCanvasResizeControls(bounds ui.Rect, zoom float32, _ *ui.Theme) {
	accent := s.RGB(0, 103, 198)
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, control := range canvasResizeControls(bounds, zoom) {
		r := control.rect
		// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Width(r.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(r.H) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Cursor(control.cursor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Cursor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		grip := ui.Box().Style(s.Position(s.Absolute), s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H), s.ZIndex(canvasSelectedCardZ), s.Cursor(control.cursor)).Role(ui.RoleNone)
		if control.x != 0 && control.y != 0 {
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			grip.Style(s.Background(s.RGB(255, 255, 255))).Style(s.BorderWidth(1), s.BorderColor(accent)).Style(s.Radius(4 * max(1, zoom)))
		} else {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			grip.Style(s.Background(accent))
		}
	}
}

// A resize control is part of its card even where the control extends
// outside the card. Classify the hit before choosing a modifier gesture.
func (d *Desktop) canvasPointerHitOnUI(scope canvasPointerScope, boxes []displayedCanvasBox, zoom float64, point ui.Point) (int64, displayedCanvasBox, *canvasResizeControl) {
	if !d.canvasGeometryReadyOnUI(scope) {
		return canvasAssetAt(boxes, point), displayedCanvasBox{}, nil
	}
	for box := range canvasCardHitOrder(boxes) {
		id := box.item.ID
		if id == d.selectedID || slices.Contains(d.selectedCanvasIDs, id) {
			controls := canvasResizeControls(box.bounds, float32(zoom))
			// Corners are painted above the lines and take precedence.
			for j := len(controls) - 1; j >= 0; j-- {
				control := controls[j]
				if pointInsideCanvasRect(control.rect, point) {
					return id, box, &control
				}
			}
		}
		// A card in front occludes any lower card and its controls.
		if pointInsideCanvasRect(box.bounds, point) {
			return id, box, nil
		}
	}
	return 0, displayedCanvasBox{}, nil
}

func beginCanvasResize(scope canvasPointerScope, box displayedCanvasBox, control canvasResizeControl) *canvasResize {
	for _, image := range scope.canvas.Layout.Images {
		if image.ID == box.item.ID {
			return &canvasResize{control: control, expected: image.Geometry, before: box.layoutBox}
		}
	}
	return nil
}

func (g canvasPointerGesture) resizedBox() chronolayout.Box {
	next := g.resize.before
	dx := math.Floor(float64(g.end.X-g.start.X) / g.scope.viewport.Zoom)
	dy := math.Floor(float64(g.end.Y-g.start.Y) / g.scope.viewport.Zoom)
	next.X, next.Width = resizeCanvasAxis(next.X, next.Width, dx, canvasResizeMinWidth, g.resize.control.x)
	next.Y, next.Height = resizeCanvasAxis(next.Y, next.Height, dy, canvasResizeMinHeight, g.resize.control.y)
	return next
}

func resizeCanvasAxis(origin, size, delta, minimum float64, edge int) (float64, float64) {
	if edge == 0 || delta == 0 {
		return origin, size
	}
	next := max(minimum, size+float64(edge)*delta)
	if edge < 0 {
		origin += size - next
	}
	return origin, next
}

func (g canvasPointerGesture) resizeRequest() (canvasEditRequest, bool) {
	before, after := g.resize.before, g.resizedBox()
	if before == after {
		return canvasEditRequest{}, false
	}
	id := g.resize.expected.ImageID
	return canvasEditRequest{
		resize: true, revision: g.scope.canvas.Layout.Revision,
		expected: []service.GeometryUpdate{g.resize.expected},
		before:   []service.GeometryUpdate{{ImageID: id, X: &before.X, Y: &before.Y, W: &before.Width, H: &before.Height}},
		after:    []service.GeometryUpdate{{ImageID: id, X: &after.X, Y: &after.Y, W: &after.Width, H: &after.Height}},
	}, true
}

func (g canvasPointerGesture) previewCanvasResize(boxes []displayedCanvasBox) {
	if g.resize == nil {
		return
	}
	v := g.scope.viewport
	for i := range boxes {
		box := &boxes[i]
		if box.item.ID != g.resize.expected.ImageID {
			continue
		}
		next := g.resizedBox()
		box.layoutBox = next
		box.bounds = canvasFloatRect(next.X*v.Zoom+v.X, next.Y*v.Zoom+v.Y, next.Width*v.Zoom, next.Height*v.Zoom)
		return
	}
}
