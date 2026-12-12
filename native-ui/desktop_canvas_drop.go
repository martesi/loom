package nativeui

import (
	"slices"

	"loom/internal/service"
)

func (d *Desktop) canvasExternalDropReadyOnUI(scope canvasPointerScope) bool {
	return scope.canvas != nil && d.assetLifecycleReadyOnUI() && !d.paletteRescanPending &&
		!d.promptLibrary.open && d.trashConfirmation == nil && !d.mediaPickerPending &&
		d.canvasPointer.scope.workspace == nil
}

func (d *Desktop) canvasExternalDropActionOnUI() func([]string) {
	scope := d.canvasPointerScopeOnUI()
	if !d.canvasExternalDropReadyOnUI(scope) {
		return nil
	}
	return func(paths []string) {
		d.runOnUI(func() {
			current := d.canvasPointerScopeOnUI()
			if current.workspace != scope.workspace || current.generation != scope.generation || current.mode != scope.mode ||
				!d.canvasExternalDropReadyOnUI(current) {
				return
			}
			// Use the current center at drop time. The retained Canvas target
			// outlives camera and Canvas snapshot updates.
			position := clipboardPastePosition{}
			if normalizeCanvasMode(current.mode) == string(workspaceToolbarEdit) {
				var ok bool
				position, ok = d.canvasMediaCenterOnUI()
				if !ok {
					return
				}
			}
			repo := current.workspace.Repository
			selected := slices.Clone(paths)
			d.startNativeMediaImportOnUI(repo, position.place, func() ([]int64, error) {
				return service.ImportDroppedMedia(repo.Path, selected, position.place, position.x, position.y)
			})
		})
	}
}
