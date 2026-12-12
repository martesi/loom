package nativeui

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type canvasKeyboardEdgeFocus struct {
	handle ui.Element
	scope  canvasPointerScope
	target int64
}

func (f *canvasKeyboardEdgeFocus) request(scope canvasPointerScope, id int64) {
	f.scope, f.target = scope, id
}

func (d *Desktop) renderCanvasEdgeKeyboardOnUI(host ui.Element, curves []canvasDrawnCurve) {
	c := ui.Current()
	focus := &d.canvasEdgeFocus
	scope := d.canvasPointerScopeOnUI()
	target := int64(0)
	if focus.scope == scope {
		target = focus.target
	}
	focus.request(canvasPointerScope{}, 0)
	if scope.workspace == nil {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	size := c.Size().Get()
	width, height := size.Width, size.Height
	found := false
	for _, curve := range curves {
		point, visible := canvasKeyboardEdgeAnchor(curve.Points, width, height)
		if !visible {
			continue
		}
		id, err := strconv.ParseInt(curve.EdgeID, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		label := "Relationship: " + curve.sourceName + " to " + curve.targetName
		// TODO(mygo 1.0): .Left(point.X - canvasKeyboardEdgeRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(point.Y - canvasKeyboardEdgeRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		edge := ui.Box().Key(struct{ edgeID int64 }{id}).
			Style(s.Position(s.Absolute), s.Left(point.X-canvasKeyboardEdgeRadius), s.Top(point.Y-canvasKeyboardEdgeRadius), s.Width(canvasKeyboardEdgeRadius*2), s.Height(canvasKeyboardEdgeRadius*2), s.Radius(canvasKeyboardEdgeRadius), s.ZIndex(canvasSelectedCardZ+1)).Role(ui.RoleButton).Label(label).Checked(slices.Contains(d.selectedCanvasEdges, id)).
			Focusable().PassThrough(true).OnKey(func(event ui.KeyEvent) bool {
			return d.handleCanvasEdgeKeyboard(scope, id, point, ui.InputEvent{Kind: ui.InputKeyDown, Key: event.Key, Mods: event.Mods, Repeat: event.Repeat})
		})
		switch {
		case target == id:
			// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			edge.Ref(&focus.handle).Focus(ui.FocusOptions{PreventScroll: true})
			found = true
		case target == 0 && edge.Focused():
			edge.Ref(&focus.handle)
		}
	}
	if target != 0 && !found {
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		host.Focus()
	} else {
		restoreMissingAssetFocus(&focus.handle, host)
	}
}

func (d *Desktop) handleCanvasEdgeKeyboard(scope canvasPointerScope, id int64, point ui.Point, event ui.InputEvent) bool {
	if event.Kind != ui.InputKeyDown || event.Repeat {
		return false
	}
	handled := false
	d.runOnUI(func() {
		if scope != d.canvasPointerScopeOnUI() || d.canvasContextMenu != nil || d.canvasPointer.scope.workspace != nil {
			return
		}
		if event.Key == ui.KeyContextMenu && event.Mods == 0 || event.Key == ui.KeyF10 && event.Mods == ui.Shift {
			d.openCanvasContextMenuOnUI(scope, canvasContextTarget{kind: canvasContextEdge, id: id}, point)
			if d.canvasContextMenu != nil {
				d.canvasContextMenu.keyboardEdge = true
				handled = true
			}
			return
		}
		if event.Mods != 0 {
			return
		}
		switch event.Key {
		case ui.KeyEnter, ui.KeySpace:
			if !d.completeCanvasConnectOnUI(scope, id, true) {
				d.selectCanvasEdgeOnUI(id, false)
			}
			handled = true
		case ui.KeyEscape:
			if d.currentCanvasConnectOnUI().tool == noCanvasConnect && len(d.selectedCanvasEdges) != 0 {
				d.selectCanvasAssetOnUI(0)
				handled = true
			}
		case ui.KeyDelete, ui.KeyBackspace:
			if slices.Contains(d.selectedCanvasEdges, id) {
				handled = d.unlinkSelectedCanvasEdgesOnUI()
			}
		}
	})
	return handled
}

const canvasKeyboardEdgeRadius = 6

func canvasKeyboardEdgeAnchor(points [4]canvasDrawnPoint, width, height float32) (ui.Point, bool) {
	const radius = canvasKeyboardEdgeRadius
	if width <= 2*radius || height <= 2*radius {
		return ui.Point{}, false
	}
	inside := ui.Rect{X: radius, Y: radius, W: width - 2*radius, H: height - 2*radius}
	if point, ok := canvasCurveAnchorInRect(points, inside, 16); ok {
		return point, true
	}
	// Keep a visible ring even when only the clipped rim of an edge is on screen.
	point, ok := canvasCurveAnchorInRect(points, ui.Rect{W: width, H: height}, 16)
	if !ok {
		return ui.Point{}, false
	}
	return ui.Point{X: min(max(point.X, radius), width-radius), Y: min(max(point.Y, radius), height-radius)}, true
}

func canvasCurveAnchorInRect(curve [4]canvasDrawnPoint, bounds ui.Rect, depth int) (ui.Point, bool) {
	minX, minY, maxX, maxY := canvasEdgeControlBounds(curve)
	if maxX < bounds.X || minX >= bounds.X+bounds.W || maxY < bounds.Y || minY >= bounds.Y+bounds.H {
		return ui.Point{}, false
	}
	lo, hi := splitCanvasEdge(curve)
	mid := ui.Point{X: lo[3].X, Y: lo[3].Y}
	if pointInsideCanvasRect(bounds, mid) {
		return mid, true
	}
	if depth == 0 || canvasEdgeIsFlat(curve) {
		return clippedCanvasSegmentMidpoint(curve[0], curve[3], bounds)
	}
	if point, ok := canvasCurveAnchorInRect(lo, bounds, depth-1); ok {
		return point, true
	}
	return canvasCurveAnchorInRect(hi, bounds, depth-1)
}

func clippedCanvasSegmentMidpoint(a, b canvasDrawnPoint, bounds ui.Rect) (ui.Point, bool) {
	// Intersect the segment's visible parameter ranges for X and Y. Flat
	// segments can cross the whole viewport without an endpoint inside.
	start, end := 0.0, 1.0
	for _, axis := range [...]struct{ a, b, lo, hi float32 }{
		{a.X, b.X, bounds.X, bounds.X + bounds.W},
		{a.Y, b.Y, bounds.Y, bounds.Y + bounds.H},
	} {
		delta := float64(axis.b) - float64(axis.a)
		if delta == 0 {
			if axis.a < axis.lo || axis.a >= axis.hi {
				return ui.Point{}, false
			}
			continue
		}
		first := (float64(axis.lo) - float64(axis.a)) / delta
		last := (float64(axis.hi) - float64(axis.a)) / delta
		start = max(start, min(first, last))
		end = min(end, max(first, last))
		if start > end {
			return ui.Point{}, false
		}
	}
	t := (start + end) / 2
	point := ui.Point{
		X: float32(float64(a.X) + (float64(b.X)-float64(a.X))*t),
		Y: float32(float64(a.Y) + (float64(b.Y)-float64(a.Y))*t),
	}
	return point, pointInsideCanvasRect(bounds, point)
}
