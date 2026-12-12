package nativeui

import (
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type canvasKeyboardEdgeFocus struct {
	handle  ui.Element
	mounted map[int64]ui.Element
}

func (f *canvasKeyboardEdgeFocus) request(host ui.Element, id int64) {
	if edge := f.mounted[id]; edge.Valid() {
		edge.Focus(ui.FocusOptions{PreventScroll: true})
	} else {
		host.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

type canvasKeyboardEdgeRow struct {
	id       int64
	point    ui.Point
	label    string
	selected bool
}

func (d *Desktop) renderCanvasEdgeKeyboardOnUI(host ui.Element, frame func() canvasFrame) {
	c := ui.Current()
	focus := &d.canvasEdgeFocus
	mounted := make(map[int64]ui.Element)
	focus.mounted = mounted
	generation := d.generation
	ui.ForStore(func() []canvasKeyboardEdgeRow {
		f, size := frame(), c.Size().Get()
		rows := make([]canvasKeyboardEdgeRow, 0, len(f.curves))
		for _, curve := range f.curves {
			point, visible := canvasKeyboardEdgeAnchor(curve.Points, size.Width, size.Height)
			id, err := strconv.ParseInt(curve.EdgeID, 10, 64)
			if visible && err == nil && id > 0 {
				rows = append(rows, canvasKeyboardEdgeRow{id, point, "Relationship: " + curve.sourceName + " to " + curve.targetName,
					slices.Contains(f.selectedEdges, id)})
			}
		}
		return rows
	}, func(row canvasKeyboardEdgeRow) int64 { return row.id }, func(row *ui.Store[canvasKeyboardEdgeRow]) {
		id := row.Peek().id
		edge := ui.Box().
			Style(s.Position(s.Absolute), s.Left(func() float32 { return row.Get().point.X - canvasKeyboardEdgeRadius }),
				s.Top(func() float32 { return row.Get().point.Y - canvasKeyboardEdgeRadius }),
				s.Width(canvasKeyboardEdgeRadius*2), s.Height(canvasKeyboardEdgeRadius*2),
				s.Radius(canvasKeyboardEdgeRadius), s.ZIndex(canvasSelectedCardZ+1)).
			Role(ui.RoleButton).Label(func() string { return row.Get().label }).Checked(func() bool { return row.Get().selected }).
			Focusable().FocusRing(true).PassThrough(true).OnKey(func(event ui.KeyEvent) bool {
			return d.handleCanvasEdgeKeyboard(generation, id, row.Peek().point, event)
		})
		mounted[id] = edge
		edge.OnFocus(func(focused bool) {
			if focused {
				focus.handle = edge
			} else if focus.handle == edge {
				focus.handle = ui.Element{}
			}
		})
		ui.OnCleanup(func() {
			delete(mounted, id)
			if focus.handle == edge {
				focus.handle = ui.Element{}
				host.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
	})
}

func (d *Desktop) handleCanvasEdgeKeyboard(generation uint64, id int64, point ui.Point, event ui.KeyEvent) bool {
	if event.Repeat {
		return false
	}
	handled := false
	d.runOnUI(func() {
		scope := d.canvasPointerScopeOnUI()
		if scope.workspace == nil || scope.generation != generation || d.canvasContextMenu != nil || d.canvasPointer.scope.workspace != nil {
			return
		}
		if _, exists := canvasRelationship(scope.canvas, id); !exists {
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
