package nativeui

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

// React Flow moves selected Edit cards by world units, without a drag
// transaction. Only explicit geometry operations may write these poses.
type canvasNudge struct {
	savedX, savedY float64
	placed         bool
	position       chronolayout.Point
}

func canvasNudgeKeys(target ui.Element, nudge func(chronolayout.Point)) {
	if nudge == nil || !target.Focused() {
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
			if target.Shortcut(mods, step.key) {
				distance := 5.0
				if mods&ui.Shift != 0 {
					distance = 20
				}
				nudge(chronolayout.Point{X: distance * step.x, Y: distance * step.y})
			}
		}
	}
}

func (d *Desktop) canvasNudgeActionOnUI(c *ui.Context) (func(chronolayout.Point), bool) {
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
			if w.canvasNudges == nil {
				w.canvasNudges = make(map[int64]canvasNudge)
			}
			w.canvasNudges[item.ID] = canvasNudge{item.CanvasX, item.CanvasY, item.Placed, next}
			box.layout.X, box.layout.Y = next.X, next.Y
		}
		c.Invalidate()
	}, d.canvasMarqueeCurrentOnUI(scope)
}

func (w *WorkspaceData) restoreCanvasNudges(boxes []canvasWorldBox) {
	if len(w.canvasNudges) == 0 {
		return
	}
	// Keep other cards' temporary positions if a saved edit touched only
	// part of the board. A changed or removed card gets its new base pose.
	remaining := make(map[int64]canvasNudge, len(w.canvasNudges))
	for i := range boxes {
		box := &boxes[i]
		item := box.item
		nudge, ok := w.canvasNudges[item.ID]
		if ok && nudge.matches(item) {
			box.layout.X, box.layout.Y = nudge.position.X, nudge.position.Y
			remaining[item.ID] = nudge
		}
	}
	w.canvasNudges = remaining
}

func (n canvasNudge) matches(item service.ImageInfo) bool {
	return item.Placed == n.placed && item.CanvasX == n.savedX && item.CanvasY == n.savedY
}

// Commands run after the UI frame. Carry a copy of its Edit poses only
// for the layout revision that produced them, never a live workspace map.
type canvasNudgeSnapshot struct {
	revision string
	byID     map[int64]canvasNudge
}

func (w *WorkspaceData) captureCanvasNudges() canvasNudgeSnapshot {
	if normalizeCanvasMode(w.Mode) != string(workspaceToolbarEdit) || w.Canvas == nil ||
		w.Canvas.Layout == nil || len(w.canvasNudges) == 0 {
		return canvasNudgeSnapshot{}
	}
	byID := make(map[int64]canvasNudge, len(w.canvasNudges))
	for _, item := range w.Canvas.Images {
		if nudge, ok := w.canvasNudges[item.ID]; ok && nudge.matches(item) {
			byID[item.ID] = nudge
		}
	}
	return canvasNudgeSnapshot{w.Canvas.Layout.Revision, byID}
}

func (n canvasNudgeSnapshot) applyFit(revision string, boxes []chronolayout.Box) {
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

func (n canvasNudgeSnapshot) applyHistoryBefore(revision string, before []service.GeometryUpdate) {
	if revision != n.revision || len(n.byID) == 0 {
		return
	}
	for i := range before {
		if item, ok := n.byID[before[i].ImageID]; ok {
			position := item.position
			before[i].X, before[i].Y = &position.X, &position.Y
		}
	}
}
