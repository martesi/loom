package nativeui

import (
	"cmp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderCanvasInspectorAssetState(state *inspectorState) {
	drawer := d.drawerOwnsAssetSelectionOnUI()
	if state != nil {
		drawer = state.scope.drawer
	}
	ready := d.assetLifecycleReadyOnUI() && d.trashConfirmation == nil && !d.competingTrashModalOnUI()
	if state != nil {
		ready = ready && !state.busy && !state.confirm && d.inspectorScopeCurrentOnUI(state.scope)
	}
	if state == nil && (!drawer || !d.trashViewOnUI()) {
		return
	}
	ui.Text("State").Role(ui.RoleHeading).Style(s.FontWeight(650))
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state != nil {
			archived := !slices.ContainsFunc(state.records, func(record inspectorRecord) bool { return !record.image.Archived })
			action, label := "archive-selection", "Archive"
			if archived {
				action, label = "unarchive-selection", "Unarchive"
			}
			var request *assetLifecycleRequest
			if ready {
				if drawer {
					request = d.inspectorAssetLifecycleRequestOnUI(state, action, nil)
				} else if ids := d.archiveTargetsOnUI(!archived); len(ids) != 0 {
					request = &assetLifecycleRequest{source: d.workspace, action: action, ids: ids}
				}
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			ui.Button(label).Disabled(request == nil).OnClick(func() {
				d.runOnUI(func() {
					if request != nil && d.inspector == state && d.inspectorScopeCurrentOnUI(state.scope) {
						d.submitAssetLifecycleOnUI(request)
					}
				})
			})
		} else if drawer {
			var request *assetLifecycleRequest
			if ready {
				request = d.drawerAssetLifecycleRequestOnUI(restoreAssetsAction)
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			ui.Button("Restore from trash").Disabled(request == nil).OnClick(func() {
				d.runOnUI(func() {
					if request != nil {
						d.startTrashRequestOnUI(request)
					}
				})
			})
		}
		var request *assetLifecycleRequest
		if ready && state != nil && !slices.ContainsFunc(state.records, func(record inspectorRecord) bool {
			return record.image.Missing || record.image.Trashed
		}) {
			if drawer {
				request = d.inspectorAssetLifecycleRequestOnUI(state, trashAssetsAction, nil)
			} else if targets := d.canvasInspectorTrashTargetsOnUI(state); len(targets) != 0 {
				request = &assetLifecycleRequest{source: d.workspace, action: trashAssetsAction, ids: slices.Clone(state.scope.ids), batchTargets: targets}
			}
		}
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.Button("Move to trash").Disabled(request == nil).OnClick(func() {
			d.runOnUI(func() {
				if request == nil || state == nil || d.inspector != state || !d.inspectorScopeCurrentOnUI(state.scope) {
					return
				}
				d.startTrashRequestOnUI(request)
				if d.trashConfirmation != nil {
					if drawer {
						d.trashConfirmation.assetsInspector = state
					} else {
						d.trashConfirmation.canvasInspector = state
					}
				}
			})
		})
	})
}

func (d *Desktop) inspectorAssetLifecycleRequestOnUI(state *inspectorState, action string, confirm *assetTrashConfirmation) *assetLifecycleRequest {
	switch action {
	case "archive-selection", "unarchive-selection", trashAssetsAction:
	default:
		return nil
	}
	if state == nil || d.inspector != state || !state.scope.drawer || !state.docked || state.busy || state.confirm ||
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
