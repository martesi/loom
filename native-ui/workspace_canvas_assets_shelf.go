package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasAssetsShelfState struct {
	workspace     *WorkspaceData
	generation    uint64
	press         *canvasShelfAssetPress
	release       *canvasShelfPlacement
	dropAmbiguous bool
}

type canvasAssetsShelfView struct {
	observe func(ui.InputEvent, service.Viewport)
	drop    func(canvasShelfAssetSource)
}

func (d *Desktop) canvasAssetsShelfAvailableOnUI() bool {
	scope := d.canvasPointerScopeOnUI()
	return scope.canvas != nil && normalizeCanvasMode(scope.mode) == string(workspaceToolbarEdit) &&
		d.trashConfirmation == nil && d.folderCreate == nil && !d.mediaPickerPending && d.canvasPointer.scope.workspace == nil
}

func (d *Desktop) canvasAssetPlacementViewOnUI(shelf *canvasAssetsShelfState) *canvasAssetsShelfView {
	return &canvasAssetsShelfView{
		observe: func(event ui.InputEvent, painted service.Viewport) {
			d.captureCanvasShelfRelease(shelf, event, painted)
		},
		drop: func(source canvasShelfAssetSource) {
			d.runOnUI(func() { d.dropCanvasShelfAssetsOnUI(shelf, source) })
		},
	}
}
