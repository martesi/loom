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
		(!shelf.drawer && shelf != d.currentCanvasAssetsShelfOnUI()) ||
		(shelf.drawer && (shelf != d.canvasDrawers.assetsPlacement || !d.canvasDrawers.assetsVisible || d.focusCanvas ||
			shelf.workspace != d.workspace || shelf.generation != d.generation)) ||
		!d.canvasGeometryReadyOnUI(scope) || d.paletteRescanCommandID != 0 || d.paletteRescanPending {
		return canvasPointerScope{}
	}
	return scope
}

func (d *Desktop) bindCanvasShelfAssetDragOnUI(shelf *canvasAssetsShelfState, row ui.Element, asset service.LibraryRow) {
	d.bindCanvasAssetDragOnUI(shelf, row, asset, assetFolderDrag{})
}

func (d *Desktop) bindCanvasAssetDragOnUI(shelf *canvasAssetsShelfState, row ui.Element, asset service.LibraryRow, folderMove assetFolderDrag) {
	if asset.ID <= 0 || asset.Missing || asset.Trashed {
		return
	}
	canPlace := !asset.Archived && d.canvasShelfDropScopeOnUI(shelf).canvas != nil
	if !canPlace && folderMove.id == 0 {
		return
	}
	if !canPlace {
		shelf = nil
	}
	source := canvasShelfAssetSource{shelf: shelf, id: asset.ID, folderMove: folderMove}
	row.Drag(source)
	if !canPlace {
		return
	}
	row.ObserveInput(func(event ui.InputEvent) {
		if event.Kind != ui.InputPointerDown || event.Button != 0 {
			return
		}
		d.runOnUI(func() { d.beginCanvasShelfPressOnUI(shelf, source) })
	})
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
	selected := shelf.selected
	if shelf.drawer {
		selected = d.canvasDrawers.assetsSelection
	}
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
