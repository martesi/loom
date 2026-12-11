package nativeui

import (
	"math"
	"slices"
	"strings"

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

func (d *Desktop) canvasSelectionGeometryOnUI(c *ui.Context, action string) {
	if c == nil || !d.canvasSelectionGeometryReadyOnUI() || d.palette.Open || !validViewport(d.workspace.Viewport) {
		return
	}
	// Wails advertises Arrange Subgraph in the palette for one card but
	// the Edit projection leaves that selection unchanged.
	if len(d.selectedCanvasIDs) == 0 {
		return
	}
	w := d.workspace
	width := workspaceCanvasLayoutWidth(w, float64(d.canvasHost.Bounds(c).W)/w.Viewport.Zoom)
	boxes := displayedCanvasBoxesForMode(w.Canvas.Images, w.Canvas.Relationships, w.Mode,
		w.Viewport, width, workspaceCanvasGroupSpacing(w))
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

func canvasSelectionGeometryControls(c *ui.Context, action func(string)) {
	for _, button := range []struct{ label, command string }{
		{"Align horizontally", alignCanvasHorizontal},
		{"Align vertically", alignCanvasVertical},
		{"Arrange Subgraph", arrangeCanvasSelected},
	} {
		if ui.Button(c, button.label).Disabled(action == nil).Clicked() && action != nil {
			action(button.command)
		}
	}
}

func workspaceFeedback(c *ui.Context, page workspacePage, mode, errorText string, actions workspaceActions, theme *ui.Theme) {
	if page == canvasPage {
		canvasFeedbackBar(c, mode, actions, theme)
	} else {
		if actions.AssetFolderMoveNotice != "" {
			ui.Text(c, actions.AssetFolderMoveNotice).Role(ui.RoleStatus).Padding(4, 16).FontSize(12).Wrap()
		}
		if strings.HasPrefix(actions.ArrangeStatus, "Undo ") ||
			strings.HasPrefix(actions.ArrangeStatus, "Redo ") || strings.HasPrefix(actions.ArrangeStatus, "Nothing to ") {
			arrangeStatus(c, actions, theme)
		}
	}
	if errorText != "" {
		ui.Text(c, errorText).Padding(10, 16).TextColor(theme.Danger)
	}
	if page != canvasPage && strings.HasPrefix(actions.CameraStatus, "Camera not saved:") {
		ui.Text(c, actions.CameraStatus).Padding(10, 16).TextColor(theme.Danger)
	}
}

func canvasFeedbackBar(c *ui.Context, mode string, actions workspaceActions, theme *ui.Theme) {
	// Reserve a stable status region so a newly visible success/error line
	// does not move the canvas and invalidate the camera center or pointer
	// targets while a gesture is completing.
	ui.Box(c).FillWidth().Height(48).Padding(0, 16).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				if actions.ModeStatus != "" {
					color := theme.TextMuted
					if actions.ReconciliationRequired || strings.HasPrefix(actions.ModeStatus, "Mode change failed:") ||
						strings.HasPrefix(actions.ModeStatus, "Canvas reload failed:") {
						color = theme.Danger
					}
					ui.Text(c, actions.ModeStatus).FontSize(11).TextColor(color)
				}
				cameraStatus(c, actions, theme)
				arrangeStatus(c, actions, theme)
			})
			if normalizeCanvasMode(mode) == string(workspaceToolbarEdit) && len(actions.SelectedCanvasIDs) > 0 {
				canvasSelectionGeometryControls(c, actions.EditCanvasSelection)
			}
		})
	})
}
