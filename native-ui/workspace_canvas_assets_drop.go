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

func (d *Desktop) bindCanvasAssetDragOnUI(shelf *canvasAssetsShelfState, row ui.Element, asset service.LibraryRow, folderMove assetFolderDrag) {
	if asset.ID <= 0 || asset.Missing || asset.Trashed || !d.canSelectActiveSurfaceOnUI() {
		return
	}
	if asset.Archived || d.canvasShelfDropScopeOnUI(shelf).canvas == nil {
		shelf = nil
	}
	if folderMove.id != 0 {
		folderMove.selectionRevision = new(uint64)
	}
	source := canvasShelfAssetSource{shelf: shelf, id: asset.ID, folderMove: folderMove}
	var workspace *WorkspaceData
	var generation, revision uint64
	row.ObserveInput(func(event ui.InputEvent) {
		if event.Kind != ui.InputPointerDown || event.Button != 0 {
			return
		}
		d.runOnUI(func() {
			workspace, generation, revision = d.workspace, d.generation, d.paletteContextRevision
			if move := &source.folderMove; move.workspace == workspace && move.generation == generation && move.folder == d.assetFolder &&
				move.selectionRevision != nil && d.assetFolderDropReadyOnUI(true) {
				*move.selectionRevision = revision
			}
			if source.shelf != nil {
				d.beginCanvasShelfPressOnUI(source.shelf, source)
			}
		})
	}).DragFrom(func() any {
		var result any
		d.runOnUI(func() {
			if workspace == nil || d.workspace != workspace || d.generation != generation ||
				d.paletteContextRevision != revision || !d.drawerAssetsVisibleOnUI() || !d.canSelectActiveSurfaceOnUI() {
				return
			}
			d.selectCanvasShelfDragSourceOnUI(source)
			result = source
		})
		return result
	})
	if shelf != nil {
		context := ui.Current()
		row.OnDragging(func(dragging bool) {
			if dragging {
				return
			}
			// OnDragging(false) is before the synchronous typed drop. Expire
			// abandoned raw releases only after that drop has had its turn.
			press := shelf.press
			context.Post(func() {
				d.runOnUI(func() {
					if shelf.press == press || shelf.press == nil {
						shelf.press, shelf.release, shelf.dropAmbiguous = nil, nil, false
					}
				})
			})
		})
	}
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
			// Invalid releases have no candidate for the synchronous typed drop.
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
