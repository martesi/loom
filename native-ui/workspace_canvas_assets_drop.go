package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// The toolkit transfers only this private same-window value. The actual
// batch is frozen by the corresponding primary press, not re-read on Drop.
type canvasShelfAssetSource struct {
	shelf      *canvasAssetsShelfState
	id         int64
	folderMove assetFolderDrag
}

type canvasShelfAssetPress struct {
	source          canvasShelfAssetSource
	scope           canvasPointerScope
	contextRevision uint64
	ids             []int64
}

type canvasShelfPlacement struct {
	press *canvasShelfAssetPress
	x, y  float64
}

func (d *Desktop) canvasShelfDropScopeOnUI(shelf *canvasAssetsShelfState) canvasPointerScope {
	scope := d.canvasPointerScopeOnUI()
	if shelf == nil || !d.canvasAssetsShelfAvailableOnUI() ||
		shelf != d.canvasDrawers.assetsPlacement || !d.drawerAssetsVisibleOnUI() ||
		shelf.workspace != d.workspace || shelf.generation != d.generation ||
		!d.canvasGeometryReadyOnUI(scope) || d.paletteRescanCommandID != 0 || d.paletteRescanPending {
		return canvasPointerScope{}
	}
	return scope
}

// MyGo v0.10.0 starts a typed drag at four untransformed DIPs.
const canvasShelfDragStartDistance = 4

type canvasShelfDragBinding struct {
	source               canvasShelfAssetSource
	workspace            *WorkspaceData
	generation, revision uint64
	origin               ui.Point
	pressed, started     bool
}

func (d *Desktop) bindCanvasAssetDragOnUI(shelf *canvasAssetsShelfState, row ui.Element, asset service.LibraryRow, folderMove assetFolderDrag) {
	// Leave a live toolkit source mounted if a modal takes focus so its
	// eventual release terminates the drag. The placement scope rejects it.
	dragging := row.Dragging()
	if asset.ID <= 0 || asset.Missing || asset.Trashed || (!dragging && !d.canSelectActiveSurfaceOnUI()) {
		return
	}
	binding := ui.Local(row, "assets-drag-binding", func() canvasShelfDragBinding { return canvasShelfDragBinding{} })
	if binding.source.id != asset.ID || (!dragging && (!binding.pressed || binding.started)) {
		if asset.Archived || d.canvasShelfDropScopeOnUI(shelf).canvas == nil {
			shelf = nil
		}
		if folderMove.id != 0 {
			folderMove.selectionRevision = new(uint64)
		}
		*binding = canvasShelfDragBinding{source: canvasShelfAssetSource{
			shelf: shelf, id: asset.ID, folderMove: folderMove,
		}}
	}
	source := binding.source
	row.Drag(source)
	if source.shelf != nil {
		row.ObserveInput(func(event ui.InputEvent) {
			if event.Kind == ui.InputPointerDown && event.Button == 0 {
				d.runOnUI(func() { d.beginCanvasShelfPressOnUI(source.shelf, source) })
			}
		})
	}
	row.HandleInput(func(event ui.InputEvent) bool {
		if event.Button != 0 || event.Kind != ui.InputPointerDown && event.Kind != ui.InputPointerMove && event.Kind != ui.InputPointerUp {
			return false
		}
		d.runOnUI(func() {
			switch event.Kind {
			case ui.InputPointerDown:
				binding.pressed, binding.started = true, false
				binding.origin = ui.Point{X: event.X, Y: event.Y}
				binding.workspace, binding.generation, binding.revision = d.workspace, d.generation, d.paletteContextRevision
			case ui.InputPointerMove:
				dx, dy := event.X-binding.origin.X, event.Y-binding.origin.Y
				// Match MyGo's typed drag threshold in these untransformed rows.
				// Element handles expire before this input callback.
				if !binding.pressed || binding.started || dx*dx+dy*dy < canvasShelfDragStartDistance*canvasShelfDragStartDistance || !d.drawerAssetsVisibleOnUI() ||
					!d.canSelectActiveSurfaceOnUI() || d.workspace != binding.workspace || d.generation != binding.generation ||
					d.paletteContextRevision != binding.revision {
					return
				}
				binding.started = true
				d.selectCanvasShelfDragSourceOnUI(source)
			case ui.InputPointerUp:
				binding.pressed = false
			}
		})
		return false
	})
}

func (d *Desktop) selectCanvasShelfDragSourceOnUI(source canvasShelfAssetSource) {
	if !slices.Contains(d.currentVisibleAssetIDsOnUI(), source.id) {
		return
	}
	selected := d.canvasDrawers.assetsSelection
	if slices.Contains(selected, source.id) {
		if d.drawerOwnsAssetSelectionOnUI() {
			return
		}
	} else {
		selected = []int64{source.id}
	}
	folderValid := source.folderMove.selectionRevision != nil && d.assetFolderDragCurrentOnUI(source.folderMove)
	var press *canvasShelfAssetPress
	if source.shelf != nil && d.canvasShelfPressCurrentOnUI(source.shelf.press) && source.shelf.press.source == source {
		press = source.shelf.press
	}
	d.setDrawerAssetSelectionOnUI(selected, d.canvasDrawers.assetsAnchor)
	// Rebind only the literal gesture that changed this selection. This
	// keeps selection, generation, and release fences for all other drags.
	if folderValid {
		*source.folderMove.selectionRevision = d.paletteContextRevision
	}
	if press != nil {
		press.contextRevision = d.paletteContextRevision
	}
}

func (d *Desktop) beginCanvasShelfPressOnUI(shelf *canvasAssetsShelfState, source canvasShelfAssetSource) {
	shelf.press = nil
	// MyGo exposes only one typed result at the next build. If another
	// press arrives before then, it can share the first source identity.
	// Keep its release from replacing the first and reject both.
	if shelf.release != nil || shelf.dropAmbiguous {
		shelf.dropAmbiguous = true
		return
	}
	scope := d.canvasShelfDropScopeOnUI(shelf)
	if scope.canvas == nil {
		return
	}
	selected := d.canvasDrawers.assetsSelection
	ids := []int64{source.id}
	if slices.Contains(selected, source.id) {
		ids = slices.Clone(selected)
	}
	if canvasShelfAssetsAvailable(scope.workspace.Assets, ids) {
		shelf.press = &canvasShelfAssetPress{source: source, scope: scope, contextRevision: d.paletteContextRevision, ids: ids}
	}
}

func canvasShelfAssetsAvailable(rows []service.LibraryRow, ids []int64) bool {
	for _, id := range ids {
		if !slices.ContainsFunc(rows, func(row service.LibraryRow) bool {
			return row.ID == id && !row.Archived && !row.Missing && !row.Trashed
		}) {
			return false
		}
	}
	return len(ids) > 0
}

func (d *Desktop) canvasShelfPressCurrentOnUI(press *canvasShelfAssetPress) bool {
	return press != nil && press.contextRevision == d.paletteContextRevision &&
		press.scope == d.canvasShelfDropScopeOnUI(press.source.shelf)
}

func (d *Desktop) captureCanvasShelfRelease(shelf *canvasAssetsShelfState, event ui.InputEvent, painted service.Viewport) {
	if event.Kind != ui.InputPointerUp || event.Button != 0 {
		return
	}
	d.runOnUI(func() {
		// Consume the physical press here, not in the next frame. A
		// second release cannot overwrite the exact point of this drop.
		press := shelf.press
		shelf.press = nil
		if shelf.release != nil || shelf.dropAmbiguous {
			return
		}
		if event.Canceled || !d.canvasShelfPressCurrentOnUI(press) || painted != press.scope.viewport || !validViewport(painted) {
			// An unauthorized raw up can still have an older typed result
			// waiting. Do not pair it with any subsequent press this frame.
			shelf.dropAmbiguous = true
			return
		}
		// ObserveInput sees the exact release in host axes, before MyGo
		// processes the typed Drop. A subsequent pointer move cannot shift it.
		x, y := (float64(event.X)-painted.X)/painted.Zoom, (float64(event.Y)-painted.Y)/painted.Zoom
		if finiteCanvasValue(x) && finiteCanvasValue(y) {
			shelf.release = &canvasShelfPlacement{press: press, x: x, y: y}
		} else {
			shelf.dropAmbiguous = true
		}
	})
}

func (d *Desktop) dropCanvasShelfAssetsOnUI(shelf *canvasAssetsShelfState, source canvasShelfAssetSource) {
	placement, ambiguous := shelf.release, shelf.dropAmbiguous
	// Expire unmatched releases and the ambiguity fence at this build.
	shelf.release, shelf.dropAmbiguous = nil, false
	if ambiguous || placement == nil || source != placement.press.source || !d.canvasShelfPressCurrentOnUI(placement.press) ||
		!canvasShelfAssetsAvailable(d.workspace.Assets, placement.press.ids) {
		return
	}
	d.queueCanvasEditOnUI(canvasEditRequest{placement: placement, revision: placement.press.scope.canvas.Layout.Revision})
}
