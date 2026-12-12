package nativeui

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type assetListTrashAction struct {
	label string
	run   func()
}

// Both the explicit command and Trash shortcuts use the matched Assets batch.
// Permanent Purge keeps its separate selection and file-identity requirements.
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

func (d *Desktop) drawerAssetTrashShortcutRequestOnUI() *assetLifecycleRequest {
	ids := d.canvasDrawers.assetsSelection
	if len(ids) == 0 || !d.drawerOwnsAssetSelectionOnUI() || !d.canvasDrawers.assetsHandle.FocusWithin() ||
		d.competingTrashModalOnUI() || d.trashConfirmation != nil || d.assetFolder == nil && d.assetStatus == assetStatusAll {
		return nil
	}
	// Use the row menu's exact file targets and confirmation, but do not
	// silently omit a selected row that changed or cannot be trashed.
	request := d.assetMenuLifecycleRequestOnUI(ids[0], trashAssetsAction, true)
	if request == nil || !slices.Equal(ids, request.ids) {
		return nil
	}
	return request
}

func (d *Desktop) installAssetTrashShortcut() {
	c := ui.Current()
	if c.FocusTakesText() || d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return
	}
	if d.drawerOwnsAssetSelectionOnUI() && d.canvasDrawers.assetsHandle.FocusWithin() {
		if purge := d.drawerAssetLifecycleRequestOnUI(purgeAssetsAction); purge != nil {
			for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
				// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
				ui.Shortcut(ui.Shift, key, func() {
					if c.FocusTakesText() || c.ShortcutRepeated() {
						return
					}
					d.runOnUI(func() {
						current := d.drawerAssetLifecycleRequestOnUI(purgeAssetsAction)
						if current != nil && current.source == purge.source && current.batchRevision == purge.batchRevision &&
							slices.Equal(current.purgeTargets, purge.purgeTargets) && d.canvasDrawers.assetsHandle.FocusWithin() &&
							d.trashConfirmation == nil && !d.competingTrashModalOnUI() {
							d.startTrashRequestOnUI(current)
						}
					})
				})
			}
		}
	}
	drawer := d.drawerAssetTrashShortcutRequestOnUI()
	batch := d.assetListTrashActionOnUI(trashAssetsAction)
	if drawer == nil && batch.run == nil && len(d.trashTargetsOnUI(trashAssetsAction)) == 0 {
		return
	}
	for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
		ui.Shortcut(0, key, func() {
			if c.FocusTakesText() || c.ShortcutRepeated() {
				return
			}
			d.runOnUI(func() {
				if drawer != nil {
					current := d.drawerAssetTrashShortcutRequestOnUI()
					if current != nil && current.source == drawer.source && current.batchRevision == drawer.batchRevision &&
						slices.Equal(current.batchTargets, drawer.batchTargets) {
						d.startTrashRequestOnUI(current)
					}
					return
				}
				if batch.run != nil {
					batch.run()
					return
				}
				d.requestTrashActionOnUI(trashAssetsAction)
			})
		})
	}
}
