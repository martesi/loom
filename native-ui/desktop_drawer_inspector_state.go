package nativeui

import (
	"cmp"
	"slices"

	"loom/internal/service"
)

func (d *Desktop) inspectorAssetLifecycleRequestOnUI(state *inspectorState, action string, confirm *assetTrashConfirmation) *assetLifecycleRequest {
	switch action {
	case "archive-selection", "unarchive-selection", trashAssetsAction:
	default:
		return nil
	}
	if state == nil || d.inspector != state || !state.scope.drawer || !state.docked || state.busy ||
		!d.canvasDrawers.inspectorVisible || d.focusCanvas || !d.assetLifecycleReadyOnUI() ||
		!state.scope.matches(d.inspectorScopeForLifecycleOnUI(confirm)) {
		return nil
	}
	selected := d.assetsForInspectorScopeOnUI(state.scope)
	if len(selected) != len(state.scope.ids) {
		return nil
	}
	request := lifecycleRequestForRows(&assetLifecycleRequest{
		source: d.workspace, action: action, batchRevision: d.paletteContextRevision,
	}, selected, true)
	if request != nil && action == trashAssetsAction && !slices.Equal(request.ids, state.scope.ids) {
		return nil
	}
	return request
}

func (d *Desktop) assetsForInspectorScopeOnUI(scope inspectorScope) []service.LibraryRow {
	if !scope.drawer || d.workspace == nil {
		return nil
	}
	rows := d.workspace.assetSnapshot(d.assetStatus)
	if scope.folder != nil {
		rows = scope.folder.rows
	}
	selected := make([]service.LibraryRow, 0, len(scope.ids))
	for _, row := range rows {
		if _, found := slices.BinarySearch(scope.ids, row.ID); found {
			selected = append(selected, row)
		}
	}
	slices.SortFunc(selected, func(left, right service.LibraryRow) int { return cmp.Compare(left.ID, right.ID) })
	return selected
}

func (d *Desktop) canvasInspectorTrashTargetsOnUI(state *inspectorState) []service.TrashBatchTarget {
	if d.inspector != state || state == nil || !state.docked || state.scope.drawer || state.scope.page != canvasPage ||
		d.drawerOwnsAssetSelectionOnUI() || !d.canvasDrawers.inspectorVisible || d.focusCanvas ||
		!d.assetLifecycleReadyOnUI() || state.scope.generation != d.generation ||
		state.scope.path != d.workspace.Repository.Path || d.selectedID <= 0 ||
		len(state.scope.ids) != 1+len(d.selectedCanvasIDs) || !slices.Contains(state.scope.ids, d.selectedID) {
		return nil
	}
	for _, id := range d.selectedCanvasIDs {
		if !slices.Contains(state.scope.ids, id) {
			return nil
		}
	}
	targets := make([]service.TrashBatchTarget, 0, len(state.scope.ids))
	for _, id := range state.scope.ids {
		target, ok := d.canvasContextTrashTargetOnUI(id)
		if !ok {
			return nil
		}
		targets = append(targets, target)
	}
	return targets
}
