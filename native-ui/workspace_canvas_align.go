package nativeui

import (
	"math"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	alignCanvasHorizontal = "align-horizontal"
	alignCanvasVertical   = "align-vertical"
)

func (d *Desktop) canvasAlignmentReadyOnUI() bool {
	if !d.assetLifecycleReadyOnUI() || d.page != canvasPage || d.inspector != nil ||
		d.paletteRescanPending || d.trashConfirmation != nil || d.promptLibrary.open {
		return false
	}
	canvas := d.workspace.Canvas
	return canvas != nil && canvas.Layout != nil &&
		normalizeCanvasMode(d.workspace.Mode) == string(workspaceToolbarEdit) &&
		d.selectedID > 0 && len(d.selectedCanvasIDs) > 0
}

func (d *Desktop) alignCanvasOnUI(c *ui.Context, action string) {
	if c == nil || !d.canvasAlignmentReadyOnUI() || d.palette.Open || !validViewport(d.workspace.Viewport) {
		return
	}
	w := d.workspace
	width := workspaceCanvasLayoutWidth(w, float64(d.canvasHost.Bounds(c).W)/w.Viewport.Zoom)
	boxes := displayedCanvasBoxesForMode(w.Canvas.Images, w.Canvas.Relationships, w.Mode,
		w.Viewport, width, workspaceCanvasGroupSpacing(w))
	selected := append([]int64{d.selectedID}, d.selectedCanvasIDs...)
	request, changed := canvasAlignmentRequest(w.Canvas.Layout, boxes, selected, action)
	if changed {
		d.canvasPointer = canvasPointerGesture{}
		d.queueCanvasEditOnUI(request)
	}
}

func canvasAlignmentRequest(layout *service.LayoutSnapshot, boxes []displayedCanvasBox, selected []int64, action string) (canvasEditRequest, bool) {
	horizontal := action == alignCanvasHorizontal
	if !horizontal && action != alignCanvasVertical {
		return canvasEditRequest{}, false
	}
	stored := make(map[int64]service.GeometryUpdate, len(selected))
	for _, id := range selected {
		stored[id] = service.GeometryUpdate{}
	}
	for _, node := range layout.Images {
		if _, requested := stored[node.ID]; requested {
			stored[node.ID] = node.Geometry
		}
	}
	request := canvasEditRequest{revision: layout.Revision, alignment: action}
	var sum float64
	for _, box := range boxes {
		baseline, ok := stored[box.item.ID]
		if !ok {
			continue
		}
		if baseline.ImageID != box.item.ID {
			return canvasEditRequest{}, false
		}
		x, y := box.layoutBox.X, box.layoutBox.Y
		before := baseline
		before.X, before.Y = &x, &y
		request.expected = append(request.expected, baseline)
		request.before = append(request.before, before)
		if horizontal {
			sum += y
		} else {
			sum += x
		}
	}
	if len(request.before) < 2 || len(request.before) != len(selected) {
		return canvasEditRequest{}, false
	}

	// Wails uses Math.round on the mean top-left coordinate, including
	// rounding negative half ties toward +infinity.
	mean := sum / float64(len(request.before))
	target := math.Floor(mean)
	if mean-target >= 0.5 {
		target++
	}
	if !finiteCanvasValue(target) {
		return canvasEditRequest{}, false
	}
	var changed bool
	request.after = slices.Clone(request.before)
	for i := range request.after {
		coord := &request.after[i].X
		if horizontal {
			coord = &request.after[i].Y
		}
		changed = changed || **coord != target
		*coord = &target
	}
	return request, changed
}

func canvasAlignControls(c *ui.Context, align func(string)) {
	if ui.Button(c, "Align horizontally").Disabled(align == nil).Clicked() && align != nil {
		align(alignCanvasHorizontal)
	}
	if ui.Button(c, "Align vertically").Disabled(align == nil).Clicked() && align != nil {
		align(alignCanvasVertical)
	}
}
