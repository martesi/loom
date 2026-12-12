package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) assetRowMenuOnUI(row ui.Element, id int64) {
	d.assetRowMenuForSurfaceOnUI(row, id, false)
}

func (d *Desktop) assetRowMenuForSurfaceOnUI(row ui.Element, id int64, drawer bool) {
	restoreFocus := ui.Local(row, "asset-menu-escape", func() bool { return false })
	row.PopoverMenu(func(menu *ui.Menu) {
		if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
			return
		}
		rows := d.assetMenuRowsForSurfaceOnUI(id, drawer)
		if len(rows) == 0 {
			return
		}
		workspace, generation, revision := d.workspace, d.generation, d.paletteContextRevision
		var actions []ContextMenuAction
		add := func(action, label, group string, dangerous bool, run func()) {
			actions = append(actions, ContextMenuAction{
				ID: action, Label: label, Group: group, Enabled: true, Dangerous: dangerous,
				Run: func() {
					if d.workspace != workspace || d.generation != generation || d.paletteContextRevision != revision ||
						!d.assetsNavigatorSurfaceCurrentOnUI(drawer) {
						return
					}
					row.Focus()
					run()
				},
			})
		}
		if d.assetFolder != nil && len(rows) == 1 && assetFolderRenameAllowed(rows[0]) && d.assetLifecycleReadyOnUI() {
			add("rename-folder-asset", "Rename…", "file", false, func() { d.openAssetFolderRenameOnUI(id, drawer) })
		}
		if d.assetLifecycleReadyOnUI() {
			if targets := assetMenuCompressionRows(rows); len(targets) > 0 {
				add(compressAssetMenuAction, "Compress…", "file", false, func() { d.openAssetMenuCompressionOnUI(id, targets, drawer) })
			}
		}
		if scope, path := d.assetMenuRevealTargetForRowsOnUI(id, rows, drawer); path != "" && d.assetFolderReveal == nil {
			add("show-in-folders", "Show in Folders", "file", false, func() {
				if d.assetFolderReveal == nil {
					d.startAssetFolderRevealOnUI(nil, scope, path, id)
				}
			})
		}
		if scope := d.assetMenuClipboardForRowsOnUI(id, rows, drawer); scope.path != "" && !d.clipboardCopyPending && d.clipboardStageDir != "" {
			add("copy-original", "Copy original media", "file", false, func() { d.copyFilesForScopeOnUI(scope) })
		}
		if d.assetLifecycleReadyOnUI() {
			addLifecycle := func(action, label string, dangerous bool) {
				if request := d.assetMenuLifecycleRequestOnUI(id, action, drawer); request != nil {
					add(action, label, "lifecycle", dangerous, func() {
						switch action {
						case trashAssetsAction, purgeAssetsAction, restoreAssetsAction:
							d.startTrashRequestOnUI(request)
						default:
							d.submitAssetLifecycleOnUI(request)
						}
					})
				}
			}
			addLifecycle(trashAssetsAction, "Trash selected Assets", true)
			addLifecycle(restoreAssetsAction, "Restore from trash", false)
			addLifecycle(purgeAssetsAction, "Permanently purge selected assets", true)
			addLifecycle("archive-selection", "Archive", false)
			addLifecycle("unarchive-selection", "Unarchive", false)
		}
		AssetContextMenu(actions)(menu)
	}, ui.PopoverMenuOptions{
		Panel: func(panel ui.Element) {
			panel.MinWidth(226).Padding(6).Radius(8)
			if !drawer {
				return
			}
			panel.ObserveInput(func(event ui.InputEvent) {
				if event.Kind == ui.InputKeyDown && event.Key == ui.KeyEscape {
					*restoreFocus = true
				}
			})
		},
		Item: func(item ui.Element) { item.FontSize(12.5).Padding(8, 12).Radius(6) },
	})
	// MyGo restores the focus from before the menu opened. On Escape,
	// return it to the invoking drawer row without moving the scroll.
	if *restoreFocus {
		*restoreFocus = false
		row.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

// Clicking an unselected row targets that row only. Clicking a selected row
// keeps the visible selection and puts the clicked row first for item commands.
// Neither case changes the primary selection or its Shift anchor.
func (d *Desktop) assetsNavigatorSurfaceCurrentOnUI(drawer bool) bool {
	if drawer {
		return d.drawerAssetsVisibleOnUI()
	}
	return d.page == assetsPage
}

func (d *Desktop) assetMenuRowsOnUI(id int64) []service.LibraryRow {
	return d.assetMenuRowsForSurfaceOnUI(id, false)
}

func (d *Desktop) assetMenuRowsForSurfaceOnUI(id int64, drawer bool) []service.LibraryRow {
	if id <= 0 || d.closed || d.loading || d.workspace == nil || !d.assetsNavigatorSurfaceCurrentOnUI(drawer) || d.modeReconciliationRequired ||
		d.assetFolder != nil && (d.assetFolder.pending || d.assetFolder.failed) {
		return nil
	}
	if drawer {
		return d.assetMenuRowsForSelectionOnUI(id, d.canvasDrawers.assetsSelection)
	}
	return d.assetMenuRowsForSelectionOnUI(id, append([]int64{d.selectedID}, d.selectedAssetIDs...))
}

func (d *Desktop) assetMenuRowsForSelectionOnUI(id int64, selection []int64) []service.LibraryRow {
	var others []int64
	if slices.Contains(selection, id) {
		others = selection
	}
	wanted := make(map[int64]service.LibraryRow, len(others)+1)
	wanted[id] = service.LibraryRow{}
	for _, other := range others {
		if other > 0 {
			wanted[other] = service.LibraryRow{}
		}
	}
	rows, indices := d.currentVisibleAssetRowsOnUI()
	for index := range indices {
		row := rows[index]
		if _, ok := wanted[row.ID]; ok {
			wanted[row.ID] = row
			if len(wanted) == 1 {
				break
			}
		}
	}
	clicked := wanted[id]
	if clicked.ID != id {
		return nil
	}
	result := []service.LibraryRow{clicked}
	for _, other := range others {
		if row := wanted[other]; other != id && row.ID > 0 {
			result = append(result, row)
		}
	}
	return result
}

func (d *Desktop) drawerAssetLifecycleRequestOnUI(action string) *assetLifecycleRequest {
	if !d.drawerOwnsAssetSelectionOnUI() && d.inspectorUsesAssetsSelectionOnUI() {
		return d.inspectorAssetLifecycleRequestOnUI(d.inspector, action, nil)
	}
	selection := d.canvasDrawers.assetsSelection
	if !d.drawerOwnsAssetSelectionOnUI() || len(selection) == 0 {
		return nil
	}
	switch action {
	case "archive-selection", "unarchive-selection", trashAssetsAction, restoreAssetsAction, purgeAssetsAction:
	default:
		return nil
	}
	request := d.assetMenuLifecycleRequestOnUI(selection[0], action, true)
	if request != nil && (action == trashAssetsAction || action == restoreAssetsAction || action == purgeAssetsAction) && !slices.Equal(request.ids, selection) {
		return nil
	}
	return request
}

func (d *Desktop) assetMenuLifecycleRequestOnUI(id int64, action string, drawer bool) *assetLifecycleRequest {
	if !d.assetLifecycleReadyOnUI() || drawer && action == purgeAssetsAction && !d.trashViewOnUI() {
		return nil
	}
	request := &assetLifecycleRequest{
		source: d.workspace, action: action, batchRevision: d.paletteContextRevision, assetMenuID: id, menuDrawer: drawer,
	}
	return lifecycleRequestForRows(request, d.assetMenuRowsForSurfaceOnUI(id, drawer), drawer)
}

func lifecycleRequestForRows(request *assetLifecycleRequest, rows []service.LibraryRow, strict bool) *assetLifecycleRequest {
	for _, row := range rows {
		switch request.action {
		case trashAssetsAction, restoreAssetsAction:
			// The drawer can list Missing across every status. Do not pass an
			// unavailable file (or a partial drawer selection) to a file action.
			if strict && row.Missing {
				return nil
			}
			if row.Trashed != (request.action == restoreAssetsAction) || row.FilePath == "" {
				continue
			}
			request.batchTargets = append(request.batchTargets, service.TrashBatchTarget{
				ID: row.ID, Path: row.FilePath, TrashedAt: row.TrashedAt,
				Archived: row.Archived, SourceRevision: row.SourceRevision,
			})
		case purgeAssetsAction:
			// Native purge accepts only confirmed, already-trashed rows
			// with a verified file identity, never a live source.
			if !row.Trashed || row.PurgeTarget == nil {
				return nil
			}
			request.purgeTargets = append(request.purgeTargets, *row.PurgeTarget)
		case "archive-selection", "unarchive-selection":
			if row.Trashed || row.Archived == (request.action == "archive-selection") {
				continue
			}
		default:
			return nil
		}
		request.ids = append(request.ids, row.ID)
	}
	if len(request.ids) == 0 {
		return nil
	}
	return request
}

func (d *Desktop) assetMenuClipboardScopeOnUI(id int64) clipboardScope {
	return d.assetMenuClipboardForRowsOnUI(id, d.assetMenuRowsOnUI(id), false)
}

func (d *Desktop) assetMenuClipboardForRowsOnUI(id int64, rows []service.LibraryRow, drawer bool) clipboardScope {
	scope := d.clipboardBaseScopeOnUI()
	if scope.path == "" {
		return clipboardScope{}
	}
	scope.assetMenuID, scope.drawer = id, drawer
	if drawer {
		scope.folder, scope.drawerVisible = d.assetFolder, d.drawerClipboardVisibleOnUI()
	}
	for _, row := range rows {
		if !row.Missing && !row.Trashed && row.FilePath != "" {
			scope.ids = append(scope.ids, row.ID)
		}
	}
	if len(scope.ids) == 0 {
		return clipboardScope{}
	}
	return scope
}

func (d *Desktop) assetMenuRevealTargetOnUI(id int64) (inspectorScope, string) {
	return d.assetMenuRevealTargetForRowsOnUI(id, d.assetMenuRowsOnUI(id), false)
}

func (d *Desktop) assetMenuRevealTargetForRowsOnUI(id int64, rows []service.LibraryRow, drawer bool) (inspectorScope, string) {
	if len(rows) != 1 || rows[0].Missing || rows[0].Trashed || rows[0].FilePath == "" ||
		!d.assetLifecycleReadyOnUI() || d.mediaPickerPending {
		return inspectorScope{}, ""
	}
	return inspectorScope{
		path: d.workspace.Repository.Path, generation: d.generation, page: d.page,
		drawer: drawer, folder: d.assetFolder, ids: []int64{id},
	}, rows[0].FilePath
}

func (d *Desktop) showAssetMenuItemInFoldersOnUI(id int64) {
	scope, path := d.assetMenuRevealTargetOnUI(id)
	if path == "" || d.assetFolderReveal != nil || d.competingTrashModalOnUI() {
		return
	}
	d.startAssetFolderRevealOnUI(nil, scope, path, id)
}
