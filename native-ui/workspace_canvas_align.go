package nativeui

import (
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	alignCanvasHorizontal = "align-horizontal"
	alignCanvasVertical   = "align-vertical"
)

func (d *Desktop) canvasSelectionGeometryReadyOnUI() bool {
	if !d.assetLifecycleReadyOnUI() || d.page != canvasPage || d.inspectorModalOnUI() ||
		d.paletteRescanPending || d.trashConfirmation != nil || d.promptLibrary.open {
		return false
	}
	canvas := d.workspace.Canvas
	return canvas != nil && canvas.Layout != nil &&
		normalizeCanvasMode(d.workspace.Mode) == string(workspaceToolbarEdit) &&
		modeCanvasContains(canvas, d.workspace.Mode, d.selectedID)
}

func (d *Desktop) canvasSelectionGeometryOnUI(action string) {
	c := ui.Current()
	if c == nil || !d.canvasSelectionGeometryReadyOnUI() || d.palette.Open || !validViewport(d.workspace.Viewport) {
		return
	}
	// Wails advertises Arrange Subgraph in the palette for one card but
	// the Edit projection leaves that selection unchanged.
	if len(d.selectedCanvasIDs) == 0 {
		return
	}
	w := d.workspace
	width := workspaceCanvasLayoutWidth(w, float64(d.canvasHost.Bounds().W)/w.Viewport.Zoom)
	boxes := displayCanvasWorld(w.canvasWorldBoxes(w.Mode, width, workspaceCanvasGroupSpacing(w)), w.Viewport)
	selected := append([]int64{d.selectedID}, d.selectedCanvasIDs...)
	request, valid := canvasSelectedGeometry(w.Canvas.Layout, boxes, selected)
	if !valid {
		return
	}
	if action == arrangeCanvasSelected {
		configureCanvasSubgraph(&request, boxes, w.Canvas.Relationships)
	} else if !request.alignSelection(action) {
		return
	}
	d.canvasPointer = canvasPointerGesture{}
	d.queueCanvasEditOnUI(request)
}

func canvasSelectedGeometry(layout *service.LayoutSnapshot, boxes []displayedCanvasBox, selected []int64) (canvasEditRequest, bool) {
	stored := make(map[int64]service.GeometryUpdate, len(selected))
	for _, id := range selected {
		stored[id] = service.GeometryUpdate{}
	}
	for _, node := range layout.Images {
		if _, requested := stored[node.ID]; requested {
			stored[node.ID] = node.Geometry
		}
	}
	request := canvasEditRequest{revision: layout.Revision}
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
	}
	return request, len(request.before) >= 2 && len(request.before) == len(selected)
}

func (request *canvasEditRequest) alignSelection(action string) bool {
	horizontal := action == alignCanvasHorizontal
	if !horizontal && action != alignCanvasVertical {
		return false
	}
	request.alignment = action
	var sum float64
	for _, before := range request.before {
		if horizontal {
			sum += *before.Y
		} else {
			sum += *before.X
		}
	}

	// Wails uses Math.round on the mean top-left coordinate, including
	// rounding negative half ties toward +infinity.
	mean := sum / float64(len(request.before))
	target := math.Floor(mean)
	if mean-target >= 0.5 {
		target++
	}
	if !finiteCanvasValue(target) {
		return false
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
	return changed
}

func assetWorkspaceFeedback(errorText string, actions workspaceActions, theme *ui.Theme) {
	if actions.AssetFolderMoveNotice != "" {
		ui.Text(actions.AssetFolderMoveNotice).Role(ui.RoleStatus).Style(s.Padding(4, 16), s.FontSize(12))
	}
	if strings.HasPrefix(actions.ArrangeStatus, "Undo ") ||
		strings.HasPrefix(actions.ArrangeStatus, "Redo ") || strings.HasPrefix(actions.ArrangeStatus, "Nothing to ") {
		arrangeStatus(actions, theme)
	}
	if errorText != "" {
		// TODO(mygo 1.0): .TextColor(theme.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(errorText).Style(s.Padding(10, 16), s.TextColor(theme.Danger))
	}
	if strings.HasPrefix(actions.CameraStatus, "Camera not saved:") {
		// TODO(mygo 1.0): .TextColor(theme.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(actions.CameraStatus).Style(s.Padding(10, 16), s.TextColor(theme.Danger))
	}
}
