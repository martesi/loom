package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func (d *Desktop) installCanvasViewShortcuts(c *ui.Context) {
	if d.page != canvasPage || d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return
	}
	c.OnWindowShortcut(ui.Shift, ui.Key2, func() {
		d.runOnUI(func() { d.fitSelectionOnUI(c) })
	})
	c.OnWindowShortcut(ui.Cmd, ui.KeyBackslash, func() {
		d.runOnUI(func() { d.toggleFocusCanvasOnUI() })
	})
}

func (d *Desktop) canToggleFocusCanvasOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.page == canvasPage
}

func (d *Desktop) toggleFocusCanvasOnUI() bool {
	if !d.canToggleFocusCanvasOnUI() || d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return false
	}
	d.focusCanvas = !d.focusCanvas
	d.restoreCanvasFocus = true
	d.canvasPointer = canvasPointerGesture{}
	d.bumpPaletteContextOnUI()
	return true
}

func (d *Desktop) fitSelectionViewportOnUI(c *ui.Context) (service.Viewport, bool) {
	if c == nil || d.modeCommandID != 0 || d.arrangeCommandID != 0 ||
		(d.selectedID == 0 && len(d.selectedCanvasIDs) == 0) || !d.canFitCanvasOnUI(c) {
		return service.Viewport{}, false
	}
	w := d.workspace
	host := d.canvasHost.Bounds(c)
	width := workspaceCanvasLayoutWidth(w, float64(host.W)/w.Viewport.Zoom)
	selected := make(map[int64]bool, 1+len(d.selectedCanvasIDs))
	selected[d.selectedID] = true
	for _, id := range d.selectedCanvasIDs {
		selected[id] = true
	}
	var boxes []chronolayout.Box
	for _, box := range w.canvasWorldBoxes(w.Mode, width, workspaceCanvasGroupSpacing(w)) {
		if selected[box.item.ID] {
			boxes = append(boxes, box.layout)
		}
	}
	if len(boxes) == 0 {
		return service.Viewport{}, false
	}
	viewport, err := fitViewportForBoxes(boxes, float64(host.W), float64(host.H))
	return viewport, err == nil
}

func (d *Desktop) fitSelectionOnUI(c *ui.Context) bool {
	if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return false
	}
	viewport, ok := d.fitSelectionViewportOnUI(c)
	if !ok {
		return false
	}
	d.changeCameraOnUI(viewport)
	d.canvasHost.Focus(c)
	return true
}
