package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasMove struct {
	anchor           ui.Point
	ids              map[int64]struct{}
	expected, before []service.GeometryUpdate
}

func (d *Desktop) beginCanvasMoveOnUI(g canvasPointerGesture, boxes []displayedCanvasBox) *canvasMove {
	if !d.canvasEditReadyOnUI() {
		return nil
	}
	// A real drag that starts from Assets ownership grabs only its visible
	// card, not the Canvas group remembered while its outline was hidden.
	if !g.group && (g.fromAssets || d.selectedID != g.node && !slices.Contains(d.selectedCanvasIDs, g.node)) {
		d.selectCanvasAssetOnUI(g.node)
	}
	baseline := make(map[int64]service.GeometryUpdate, len(g.scope.canvas.Layout.Images))
	for _, row := range g.scope.canvas.Layout.Images {
		baseline[row.ID] = row.Geometry
	}
	move := &canvasMove{anchor: g.end, ids: make(map[int64]struct{}, 1+len(d.selectedCanvasIDs))}
	for _, box := range boxes {
		id := box.item.ID
		if d.selectedID != id && !slices.Contains(d.selectedCanvasIDs, id) {
			continue
		}
		expected, ok := baseline[id]
		if !ok {
			return nil
		}
		move.ids[id] = struct{}{}
		rect := box.layoutBox
		move.expected = append(move.expected, expected)
		move.before = append(move.before, service.GeometryUpdate{
			ImageID: id, X: &rect.X, Y: &rect.Y, W: &rect.Width, H: &rect.Height,
		})
	}
	if len(move.before) == 0 {
		return nil
	}
	return move
}

func (g canvasPointerGesture) moveRequest() (canvasEditRequest, bool) {
	dx := float64(g.end.X-g.move.anchor.X) / g.scope.viewport.Zoom
	dy := float64(g.end.Y-g.move.anchor.Y) / g.scope.viewport.Zoom
	if dx == 0 && dy == 0 {
		return canvasEditRequest{}, false
	}
	after := slices.Clone(g.move.before)
	for i := range after {
		x, y := *after[i].X+dx, *after[i].Y+dy
		after[i].X, after[i].Y = &x, &y
	}
	return canvasEditRequest{
		revision: g.scope.canvas.Layout.Revision, expected: g.move.expected, before: g.move.before, after: after,
		movePreview: &g,
	}, true
}

func (g canvasPointerGesture) previewCanvasMove(boxes []displayedCanvasBox, zoom float64) {
	if g.move == nil {
		return
	}
	dx := float64(g.end.X-g.move.anchor.X) / g.scope.viewport.Zoom
	dy := float64(g.end.Y-g.move.anchor.Y) / g.scope.viewport.Zoom
	for i := range boxes {
		box := &boxes[i]
		if _, moves := g.move.ids[box.item.ID]; !moves {
			continue
		}
		box.bounds.X += float32(dx * zoom)
		box.bounds.Y += float32(dy * zoom)
		box.layoutBox.X += dx
		box.layoutBox.Y += dy
	}
}
