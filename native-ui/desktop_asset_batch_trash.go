package nativeui

import (
	"fmt"
	"slices"

	"loom/internal/service"
)

type assetListTrashAction struct {
	label string
	run   func()
}

// Only the explicit Assets action may admit this set. Keyboard, Preview,
// Inspector and permanent Purge keep their existing selection rules.
func (d *Desktop) assetListTrashTargetsOnUI(action string) []service.TrashBatchTarget {
	trashView := d.trashViewOnUI()
	if !d.assetLifecycleReadyOnUI() || d.assetFolder == nil && d.assetStatus == assetStatusAll || !d.hasMultipleAssetListRowsOnUI() || d.selectedID <= 0 ||
		(action != trashAssetsAction && action != restoreAssetsAction) || (action == restoreAssetsAction) != trashView ||
		(d.assetFolder != nil && (d.assetFolder.pending || d.assetFolder.failed)) {
		return nil
	}
	ids := d.visibleAssetListSelectionOnUI(d.currentVisibleAssetIDsOnUI())
	if len(ids) != 1+len(d.selectedAssetIDs) {
		return nil
	}
	targets := make([]service.TrashBatchTarget, len(ids))
	positions := make(map[int64]int, len(ids))
	for i, id := range ids {
		if _, duplicate := positions[id]; id <= 0 || duplicate {
			return nil
		}
		positions[id] = i
	}
	for _, row := range d.assetSelectionRowsOnUI() {
		if i, selected := positions[row.ID]; selected && row.FilePath != "" && row.Trashed == trashView {
			targets[i] = service.TrashBatchTarget{ID: row.ID, Path: row.FilePath, TrashedAt: row.TrashedAt,
				Archived: row.Archived, SourceRevision: row.SourceRevision}
			delete(positions, row.ID)
		}
	}
	if len(positions) != 0 {
		return nil
	}
	return targets
}

func (d *Desktop) assetListTrashActionOnUI(action string) assetListTrashAction {
	if d.trashConfirmation != nil || d.competingTrashModalOnUI() {
		return assetListTrashAction{}
	}
	targets := d.assetListTrashTargetsOnUI(action)
	if len(targets) == 0 {
		return assetListTrashAction{}
	}
	source, generation, status, folder, revision := d.workspace, d.generation, d.assetStatusVersion, d.assetFolder, d.paletteContextRevision
	label := fmt.Sprintf("Move %d assets to trash", len(targets))
	if action == restoreAssetsAction {
		label = fmt.Sprintf("Restore %d assets from trash", len(targets))
	}
	return assetListTrashAction{label: label, run: func() {
		if d.trashConfirmation != nil || d.competingTrashModalOnUI() || d.workspace != source || d.generation != generation ||
			d.assetStatusVersion != status || d.assetFolder != folder || d.paletteContextRevision != revision ||
			!slices.Equal(targets, d.assetListTrashTargetsOnUI(action)) {
			return
		}
		ids := make([]int64, len(targets))
		for i, target := range targets {
			ids[i] = target.ID
		}
		d.startTrashRequestOnUI(&assetLifecycleRequest{source: source, action: action, ids: ids, batchTargets: targets, batchRevision: revision})
	}}
}
