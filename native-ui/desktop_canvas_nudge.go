package nativeui

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

// An Edit pose is visible without changing the registered geometry.
// Only an explicit geometry command can add that pose to history.
type canvasEditPose struct {
	savedX, savedY float64
	placed, staged bool
	position       chronolayout.Point
}

func canvasNudgeKeys(target ui.Element, nudge func(chronolayout.Point)) {
	if nudge == nil {
		return
	}
	for _, step := range [...]struct {
		key  ui.Key
		x, y float64
	}{
		{ui.KeyLeft, -1, 0}, {ui.KeyRight, 1, 0},
		{ui.KeyUp, 0, -1}, {ui.KeyDown, 0, 1},
	} {
		// React Flow moves the card with any arrow modifiers; only Shift
		// changes the distance. Register them only on the focused card.
		for mods := ui.Modifiers(0); mods <= ui.Shift|ui.Ctrl|ui.Alt|ui.Super; mods++ {
			// TODO(mygo 1.0): an element's shortcuts are .OnShortcut(mods, key, fn) in 1.0, or .OnKey(func(ev ui.KeyEvent) bool { … }) returning whether it took the key; window-wide, ui.Shortcut(mods, key, fn)
			modifiers := mods
			target.OnShortcut(modifiers, step.key, func() {
				distance := 5.0
				if modifiers&ui.Shift != 0 {
					distance = 20
				}
				nudge(chronolayout.Point{X: distance * step.x, Y: distance * step.y})
			})
		}
	}
}

func (d *Desktop) canvasNudgeActionOnUI() (func(chronolayout.Point), bool) {
	c := ui.Current()
	scope := d.canvasPointerScopeOnUI()
	ready := func() bool {
		return scope == d.canvasPointerScopeOnUI() && d.canvasGeometryReadyOnUI(scope) &&
			d.canvasPointer.scope.workspace == nil && d.canvasContextMenu == nil &&
			!d.canvasSelectionUsesAssetsOnUI() && !d.repoSwitcherOpen && !c.FocusTakesText()
	}
	if d.selectedID == 0 || !ready() {
		return nil, false
	}
	return func(delta chronolayout.Point) {
		if !ready() {
			return
		}
		w := scope.workspace
		boxes := w.canvasProjection.modes[1].boxes
		for i := range boxes {
			box := &boxes[i]
			item := box.item
			if item.ID != d.selectedID && !slices.Contains(d.selectedCanvasIDs, item.ID) {
				continue
			}
			next := chronolayout.Point{X: box.layout.X + delta.X, Y: box.layout.Y + delta.Y}
			if !finiteCanvasValue(next.X) || !finiteCanvasValue(next.Y) {
				continue
			}
			if w.canvasEditPoses == nil {
				w.canvasEditPoses = make(map[int64]canvasEditPose)
			}
			w.canvasEditPoses[item.ID] = canvasEditPose{
				savedX: item.CanvasX, savedY: item.CanvasY, placed: item.Placed,
				staged: w.canvasEditPoses[item.ID].staged, position: next,
			}
			box.layout.X, box.layout.Y = next.X, next.Y
		}
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		d.dispatcher.Invalidate()
	}, d.canvasMarqueeCurrentOnUI(scope)
}

func (w *WorkspaceData) restoreCanvasEditPoses(boxes []canvasWorldBox) {
	if len(w.canvasEditPoses) == 0 {
		return
	}
	// Keep other cards' temporary positions if a saved edit touched only
	// part of the board. A changed or removed card gets its new base pose.
	remaining := make(map[int64]canvasEditPose, len(w.canvasEditPoses))
	for i := range boxes {
		box := &boxes[i]
		item := box.item
		nudge, ok := w.canvasEditPoses[item.ID]
		if ok && nudge.matches(item) {
			box.layout.X, box.layout.Y = nudge.position.X, nudge.position.Y
			box.staged = nudge.staged
			remaining[item.ID] = nudge
		}
	}
	w.canvasEditPoses = remaining
}

func (n canvasEditPose) matches(item service.ImageInfo) bool {
	return item.Placed == n.placed && item.CanvasX == n.savedX && item.CanvasY == n.savedY
}

// Commands run after the UI frame. Carry a copy of its Edit poses only
// for the layout revision that produced them, never a live workspace map.
type canvasEditPoseSnapshot struct {
	revision string
	byID     map[int64]canvasEditPose
}

func (w *WorkspaceData) captureCanvasEditPoses() canvasEditPoseSnapshot {
	if normalizeCanvasMode(w.Mode) != string(workspaceToolbarEdit) || w.Canvas == nil ||
		w.Canvas.Layout == nil || len(w.canvasEditPoses) == 0 {
		return canvasEditPoseSnapshot{}
	}
	byID := make(map[int64]canvasEditPose, len(w.canvasEditPoses))
	linked := linkedCanvasImageIDs(w.Canvas.Relationships)
	for _, item := range w.Canvas.Images {
		if pose, ok := w.canvasEditPoses[item.ID]; ok && pose.matches(item) {
			byID[item.ID] = pose
		} else if w.restoredEdit[item.ID] && !item.Placed && !linked[item.ID] {
			byID[item.ID] = canvasEditPose{} // Restored loose cards are displayed at the origin.
		}
	}
	return canvasEditPoseSnapshot{w.Canvas.Layout.Revision, byID}
}

func (n canvasEditPoseSnapshot) applyFit(revision string, boxes []chronolayout.Box) {
	if revision != n.revision || len(n.byID) == 0 {
		return
	}
	for i := range boxes {
		id, err := strconv.ParseInt(boxes[i].ID, 10, 64)
		if err != nil {
			continue
		}
		if item, ok := n.byID[id]; ok {
			boxes[i].X, boxes[i].Y = item.position.X, item.position.Y
		}
	}
}

func (n canvasEditPoseSnapshot) applyHistoryBefore(revision string, before []service.GeometryUpdate) {
	if revision != n.revision || len(n.byID) == 0 {
		return
	}
	for i := range before {
		if item, ok := n.byID[before[i].ImageID]; ok {
			position := item.position
			before[i].X, before[i].Y = &position.X, &position.Y
			width := layoutGeometryDimension(before[i].W, canvasDefaultNodeWidth)
			height := layoutGeometryDimension(before[i].H, canvasDefaultNodeHeight)
			before[i].W, before[i].H = &width, &height
		}
	}
}
