package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) canvasExternalDropReadyOnUI(scope canvasPointerScope) bool {
	return scope.canvas != nil && d.assetLifecycleReadyOnUI() && !d.paletteRescanPending &&
		!d.promptLibrary.open && d.trashConfirmation == nil && !d.mediaPickerPending &&
		d.canvasPointer.scope.workspace == nil
}

func (d *Desktop) canvasExternalDropActionOnUI() func(*ui.Context, []string) {
	scope := d.canvasPointerScopeOnUI()
	if !d.canvasExternalDropReadyOnUI(scope) {
		return nil
	}
	return func(c *ui.Context, paths []string) {
		if scope != d.canvasPointerScopeOnUI() || !d.canvasExternalDropReadyOnUI(scope) {
			return
		}
		// Match Wails external drops: editable Canvas places at its center;
		// View imports without placing and reveals the new Assets selection.
		position := clipboardPastePosition{}
		if normalizeCanvasMode(scope.mode) == string(workspaceToolbarEdit) {
			var ok bool
			position, ok = d.canvasMediaCenterOnUI(c)
			if !ok {
				return
			}
		}
		repo := scope.workspace.Repository
		selected := slices.Clone(paths)
		d.startNativeMediaImportOnUI(repo, position.place, func() ([]int64, error) {
			return service.ImportDroppedMedia(repo.Path, selected, position.place, position.x, position.y)
		})
	}
}
