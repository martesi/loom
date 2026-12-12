package nativeui

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const canvasFitsByPosition = runtime.GOOS == "linux"

var canvasViewShortcuts = [...]struct {
	id string
	shortcutChord
	physical ui.KeyCode
}{
	{"fit-all", shortcutChord{ui.Shift, ui.Key1}, ui.CodeDigit1},
	{"fit-selection", shortcutChord{ui.Shift, ui.Key2}, ui.CodeDigit2},
	{"reset-zoom", shortcutChord{ui.Cmd, ui.Key0}, ui.CodeUnknown},
	{"zoom-in", shortcutChord{ui.Cmd, ui.KeyEqual}, ui.CodeUnknown},
	{"zoom-out", shortcutChord{ui.Cmd, ui.KeyMinus}, ui.CodeUnknown},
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

func (d *Desktop) canUseCanvasViewShortcutsOnUI() bool {
	c := ui.Current()
	return d.page == canvasPage && !d.competingTrashModalOnUI() && d.trashConfirmation == nil &&
		d.canvasContextMenu == nil && (c == nil || !c.FocusTakesText())
}

func (d *Desktop) installCanvasViewShortcuts() {
	c := ui.Current()
	if !d.canUseCanvasViewShortcutsOnUI() {
		return
	}
	for _, shortcut := range canvasViewShortcuts {
		if canvasFitsByPosition && shortcut.physical != ui.CodeUnknown {
			continue
		}
		// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
		ui.Shortcut(shortcut.mods, shortcut.key, func() {
			d.runOnUI(func() {
				if d.canUseCanvasViewShortcutsOnUI() && !c.ShortcutRepeated() {
					d.runPaletteActionOnUI(shortcut.id)
				}
			})
		})
	}
	d.onCustomizableShortcut("toggle-focus-canvas", func() {
		d.runOnUI(func() {
			if d.canUseCanvasViewShortcutsOnUI() && !c.ShortcutRepeated() {
				d.toggleFocusCanvasOnUI()
			}
		})
	})
}

// GTK can report a shifted digit without a logical key. Use the top-row
// position for these default shortcuts, as Wails does.
func (d *Desktop) observeCanvasFitKeys(event ui.InputEvent) {
	if !canvasFitsByPosition {
		return
	}
	// These events can move focus before the next frame reads it.
	if event.Kind == ui.InputPointerDown && event.Button == 0 ||
		event.Kind == ui.InputKeyDown && (event.Key == ui.KeyTab || event.Code == ui.CodeTab) {
		d.runOnUI(func() {
			d.pendingCanvasFit = canvasFitKey{}
			d.canvasFitFocusReady = false
		})
		return
	}
	if event.Kind != ui.InputKeyDown || event.Mods != ui.Shift || event.Repeat {
		return
	}
	for _, shortcut := range canvasViewShortcuts {
		if shortcut.physical == ui.CodeUnknown ||
			(event.Code != shortcut.physical && (event.Code != ui.CodeUnknown || event.Key != shortcut.key)) {
			continue
		}
		d.runOnUI(func() {
			// TODO(mygo 1.0): canUseCanvasViewShortcutsOnUI reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			if !d.canvasFitFocusReady || d.workspace == nil || d.closed || d.loading || d.repoSwitcherOpen || !d.canUseCanvasViewShortcutsOnUI() {
				return
			}
			pending := canvasFitKey{
				workspace: d.workspace, id: shortcut.id,
				contextRevision: d.paletteContextRevision, cameraIntent: d.cameraIntentSequence,
			}
			if shortcut.id == "fit-selection" {
				if !d.canvasHasFitSelectionOnUI() {
					return
				}
				pending.primary = d.selectedID
				pending.additional = slices.Clone(d.selectedCanvasIDs)
			}
			d.pendingCanvasFit = pending
		})
		return
	}
}

type canvasFitKey struct {
	workspace       *WorkspaceData
	id              string
	contextRevision uint64
	cameraIntent    uint64
	primary         int64
	additional      []int64
}

func (d *Desktop) runPendingCanvasFitOnUI() {
	c := ui.Current()
	if !canvasFitsByPosition {
		return
	}
	pending := d.pendingCanvasFit
	d.pendingCanvasFit = canvasFitKey{}
	// MyGo exposes text focus only during a build. Confirm it here and let
	// the raw observer use it until another input can move focus.
	// TODO(mygo 1.0): c.WindowActive() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	d.canvasFitFocusReady = c.WindowActive().Get() && !c.FocusTakesText()
	// TODO(mygo 1.0): canUseCanvasViewShortcutsOnUI reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if !d.canvasFitFocusReady || pending.id == "" || pending.workspace != d.workspace ||
		pending.contextRevision != d.paletteContextRevision || pending.cameraIntent != d.cameraIntentSequence ||
		d.repoSwitcherOpen || !d.canUseCanvasViewShortcutsOnUI() {
		return
	}
	// A secondary-card change can keep the same primary and palette revision.
	if pending.id == "fit-selection" && (!d.canvasHasFitSelectionOnUI() ||
		pending.primary != d.selectedID || !slices.Equal(pending.additional, d.selectedCanvasIDs)) {
		return
	}
	d.runPaletteActionOnUI(pending.id)
}

func (d *Desktop) canToggleFocusCanvasOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.page == canvasPage
}

func (d *Desktop) toggleFocusCanvasOnUI() bool {
	if !d.canToggleFocusCanvasOnUI() || d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return false
	}
	d.focusCanvas = !d.focusCanvas
	d.restoreCanvasFocus = !d.canvasHost.Valid()
	if !d.restoreCanvasFocus {
		d.canvasHost.Focus()
	}
	d.canvasPointer = canvasPointerGesture{}
	d.bumpPaletteContextOnUI()
	return true
}

func (d *Desktop) canvasHasFitSelectionOnUI() bool {
	return !d.canvasSelectionUsesAssetsOnUI() && d.modeCommandID == 0 && d.arrangeCommandID == 0 &&
		(d.selectedID != 0 || len(d.selectedCanvasIDs) != 0)
}

func (d *Desktop) fitSelectionViewportOnUI() (service.Viewport, bool) {
	c := ui.Current()
	if c == nil || !d.canvasHasFitSelectionOnUI() || !d.canFitCanvasOnUI() {
		return service.Viewport{}, false
	}
	w := d.workspace
	host := d.canvasHost.Bounds()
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

func (d *Desktop) fitSelectionOnUI() bool {
	if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return false
	}
	viewport, ok := d.fitSelectionViewportOnUI()
	if !ok {
		return false
	}
	d.changeCameraOnUI(viewport)
	d.canvasHost.Focus()
	return true
}
