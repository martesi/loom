package nativeui

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
)

type canvasKeyboardEdgeFocus struct {
	handle ui.Handle
	scope  canvasPointerScope
	target int64
}

func (f *canvasKeyboardEdgeFocus) request(scope canvasPointerScope, id int64) {
	f.scope, f.target = scope, id
}

func (d *Desktop) renderCanvasEdgeKeyboardOnUI(c *ui.Context, host ui.Element, curves []canvasDrawnCurve) {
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
	width, height := c.Size()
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
		edge := ui.Box(c.Key(struct{ edgeID int64 }{id})).
			Absolute().Left(point.X-canvasKeyboardEdgeRadius).Top(point.Y-canvasKeyboardEdgeRadius).
			Size(canvasKeyboardEdgeRadius*2, canvasKeyboardEdgeRadius*2).Radius(canvasKeyboardEdgeRadius).
			Role(ui.RoleButton).Label(label).Checked(slices.Contains(d.selectedCanvasEdges, id)).
			Focusable().PassThrough().HandleInput(func(event ui.InputEvent) bool {
			return d.handleCanvasEdgeKeyboard(scope, id, point, event)
		})
		switch {
		case target == id:
			edge.Bind(&focus.handle).Focus(ui.FocusOptions{PreventScroll: true})
			found = true
		case target == 0 && edge.Focused():
			edge.Bind(&focus.handle)
		}
	}
	if target != 0 && !found {
		host.Focus()
	} else {
		restoreMissingAssetFocus(c, &focus.handle, host)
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
			d.selectCanvasEdgeOnUI(id, false)
			handled = true
		case ui.KeyEscape:
			if len(d.selectedCanvasEdges) != 0 {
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
	// Prefer the curve midpoint and sample either side when the viewport
	// only shows part of the edge. Leave room for the built-in focus ring.
	for _, t := range [...]float32{0.5, 0.375, 0.625, 0.25, 0.75, 0.125, 0.875, 0.0625, 0.9375} {
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		p := ui.Point{
			X: a*points[0].X + b*points[1].X + c*points[2].X + d*points[3].X,
			Y: a*points[0].Y + b*points[1].Y + c*points[2].Y + d*points[3].Y,
		}
		if p.X >= canvasKeyboardEdgeRadius && p.Y >= canvasKeyboardEdgeRadius &&
			p.X < width-canvasKeyboardEdgeRadius && p.Y < height-canvasKeyboardEdgeRadius {
			return p, true
		}
	}
	return ui.Point{}, false
}
