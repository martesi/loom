package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

var canvasViewShortcuts = [...]struct {
	id string
	shortcutChord
}{
	{"fit-all", shortcutChord{ui.Shift, ui.Key1}},
	{"fit-selection", shortcutChord{ui.Shift, ui.Key2}},
	{"reset-zoom", shortcutChord{ui.Cmd, ui.Key0}},
	{"zoom-in", shortcutChord{ui.Cmd, ui.KeyEqual}},
	{"zoom-out", shortcutChord{ui.Cmd, ui.KeyMinus}},
}

func (d *Desktop) canvasControlShortcut(id string) shortcutChord {
	if id == "open-inspector" {
		id = "toggle-inspector"
	}
	if chord, ok := d.effectiveShortcut(id); ok {
		return chord
	}
	for _, shortcut := range canvasViewShortcuts {
		if id == shortcut.id {
			return shortcut.shortcutChord
		}
	}
	return shortcutChord{}
}

func (d *Desktop) installCanvasViewShortcuts(c *ui.Context) {
	canUse := func() bool {
		return d.page == canvasPage && !d.competingTrashModalOnUI() && d.trashConfirmation == nil &&
			d.canvasContextMenu == nil && !c.FocusTakesText()
	}
	if !canUse() {
		return
	}
	for _, shortcut := range canvasViewShortcuts {
		c.OnWindowShortcut(shortcut.mods, shortcut.key, func() {
			d.runOnUI(func() {
				if canUse() && !c.ShortcutRepeated() {
					d.runPaletteActionOnUI(shortcut.id, c)
				}
			})
		})
	}
	d.onCustomizableShortcut(c, "toggle-focus-canvas", func() {
		d.runOnUI(func() {
			if canUse() && !c.ShortcutRepeated() {
				d.toggleFocusCanvasOnUI()
			}
		})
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
	if c == nil || d.canvasSelectionUsesAssetsOnUI() || d.modeCommandID != 0 || d.arrangeCommandID != 0 ||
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
