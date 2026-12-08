package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// The toolkit transfers only this private same-window value. The actual
// batch is frozen by the corresponding primary press, not re-read on Drop.
type canvasShelfAssetSource struct {
	shelf *canvasAssetsShelfState
	id    int64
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
	if shelf != d.currentCanvasAssetsShelfOnUI() || !d.canvasAssetsShelfAvailableOnUI() ||
		!d.canvasGeometryReadyOnUI(scope) || d.paletteRescanCommandID != 0 || d.paletteRescanPending {
		return canvasPointerScope{}
	}
	return scope
}

func (d *Desktop) bindCanvasShelfAssetDragOnUI(shelf *canvasAssetsShelfState, row ui.Element, asset service.LibraryRow) {
	if asset.ID <= 0 || asset.Missing || asset.Trashed || d.canvasShelfDropScopeOnUI(shelf).canvas == nil {
		return
	}
	source := canvasShelfAssetSource{shelf: shelf, id: asset.ID}
	row.Drag(source).ObserveInput(func(event ui.InputEvent) {
		if event.Kind != ui.InputPointerDown || event.Button != 0 {
			return
		}
		d.runOnUI(func() {
			scope := d.canvasShelfDropScopeOnUI(shelf)
			if scope.canvas == nil {
				return
			}
			shelf.press, shelf.release = nil, nil
			ids := []int64{asset.ID}
			if slices.Contains(shelf.selected, asset.ID) {
				ids = slices.Clone(shelf.selected)
			}
			if canvasShelfAssetsAvailable(scope.workspace.Assets, ids) {
				shelf.press = &canvasShelfAssetPress{source: source, scope: scope, contextRevision: d.paletteContextRevision, ids: ids}
			}
		})
	})
}

func canvasShelfAssetsAvailable(rows []service.LibraryRow, ids []int64) bool {
	for _, id := range ids {
		if !slices.ContainsFunc(rows, func(row service.LibraryRow) bool { return row.ID == id && !row.Missing && !row.Trashed }) {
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
		press := shelf.press
		if press == nil {
			return
		}
		// Consume the physical press here, not in the next frame. A
		// second release cannot overwrite the exact point of this drop.
		shelf.press, shelf.release = nil, nil
		if event.Canceled || !d.canvasShelfPressCurrentOnUI(press) || painted != press.scope.viewport || !validViewport(painted) {
			return
		}
		// ObserveInput sees the exact release in host axes, before MyGo
		// processes the typed Drop. A subsequent pointer move cannot shift it.
		x, y := (float64(event.X)-painted.X)/painted.Zoom, (float64(event.Y)-painted.Y)/painted.Zoom
		if finiteCanvasValue(x) && finiteCanvasValue(y) {
			shelf.release = &canvasShelfPlacement{press: press, x: x, y: y}
		}
	})
}

func (d *Desktop) dropCanvasShelfAssetsOnUI(shelf *canvasAssetsShelfState, source canvasShelfAssetSource) {
	placement := shelf.release
	shelf.press, shelf.release = nil, nil
	if placement == nil || source != placement.press.source || !d.canvasShelfPressCurrentOnUI(placement.press) ||
		!canvasShelfAssetsAvailable(d.workspace.Assets, placement.press.ids) {
		return
	}
	d.queueCanvasEditOnUI(canvasEditRequest{placement: placement, revision: placement.press.scope.canvas.Layout.Revision})
}
