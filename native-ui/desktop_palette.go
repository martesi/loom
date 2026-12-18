package nativeui

import (
	"strings"
)

func (d *Desktop) bumpPaletteContextOnUI() {
	d.assetFileActionRevision++
	d.refreshPaletteContextOnUI()
}

// Switching mode changes Canvas and palette controls without rebinding the
// files targeted by already accepted read-only actions.
func (d *Desktop) refreshPaletteContextOnUI() {
	d.clearAssetsPostersOnUI()
	d.paletteContextRevision++
	if d.paletteContextRevision == 0 {
		d.paletteContextRevision = 1
	}
}

func (d *Desktop) navigateWorkspaceAssetOnUI(id int64) {
	if !d.navigateCanvasEndpointOnUI(d.canvasWorkspaceScopeOnUI(), id) {
		d.revealWorkspaceAssetOnUI(id)
	}
}

func (d *Desktop) revealWorkspaceAssetOnUI(id int64) bool {
	if !d.canvasDrawersAvailableOnUI() {
		revealed := d.revealPaletteAssetOnUI(id)
		d.pageFocus.Focus()
		return revealed
	}
	if !d.preparePaletteAssetRevealOnUI(id) || !d.setCanvasDrawerOpenOnUI(false, true) {
		return false
	}
	drawers := &d.canvasDrawers
	drawers.assetsWorkspace = d.workspace
	drawers.assetsSelection, drawers.assetsAnchor, drawers.assetsActive = []int64{id}, id, true
	drawers.assetsRevealID = id
	drawers.focus = noCanvasDrawerFocus // The mounted target receives focus and scrolls into view.
	return true
}

func (d *Desktop) revealPaletteAssetOnUI(id int64) bool {
	if !d.preparePaletteAssetRevealOnUI(id) {
		return false
	}
	d.changePageOnUI(assetsPage)
	d.selectAssetOnUI(id)
	return true
}

func (d *Desktop) preparePaletteAssetRevealOnUI(id int64) bool {
	if d.workspace == nil || id <= 0 {
		return false
	}
	archived, found := d.paletteFindAsset(id)
	if !found {
		return false
	}
	status := assetStatusActive
	if archived {
		status = assetStatusArchived
	}
	d.resetAssetFolderOnUI()
	d.assetSearch = ""
	if d.assetStatus != status {
		d.setAssetStatusOnUI(status)
	}
	if d.pairingFilter != pairingAll || d.availabilityFilter != availabilityAllActive || d.currentAssetTagKey() != 0 {
		d.pairingFilter = pairingAll
		d.availabilityFilter = availabilityAllActive
		d.savedAssetTag = nil
		d.tagFilterKey = 0
		d.assetTagFilterKey = 0
		d.filterNotice = ""
		d.rebuildAssetOrder()
		d.bumpPaletteContextOnUI()
	}
	return true
}

func (d *Desktop) runPaletteActionOnUI(id string) {
	var action *CommandAction
	current := nativePaletteCatalog(d)
	for index := range current {
		if current[index].ID == id {
			action = &current[index]
			break
		}
	}
	if action == nil || !action.Enabled || !paletteActionAllowedInMode(id, d.currentCanvasMode()) {
		return
	}
	switch id {
	case "open-assets", "toggle-assets", "close-assets":
		if d.canvasDrawersAvailableOnUI() {
			open := id == "open-assets" || id == "toggle-assets" && !d.canvasDrawers.assetsOpen
			d.setCanvasDrawerOpenOnUI(false, open)
		} else {
			d.changePageOnUI(assetsPage)
			d.pageFocus.Focus()
		}
		d.recordPaletteRecentOnUI(id)
	case "show-all-assets", "show-folders", "assets-gallery-view", "assets-list-view", "focus-asset-search", "assets-gallery-smaller", "assets-gallery-larger":
		d.runAssetNavigatorCommandOnUI(id)
	case "switch-repository":
		if d.dispatcher != nil {
			d.repoSwitcherFocus.Focus()
			d.repoSwitcherOpen = true
			d.refreshRepoSwitcherOnUI()
			d.recordPaletteRecentOnUI(id)
			d.deferUIEffect(d.dispatcher.Invalidate)
		}
	case "pin-assets", "unpin-assets", "pin-inspector", "unpin-inspector":
		d.setCanvasDrawerPinnedOnUI(strings.HasSuffix(id, "inspector"), strings.HasPrefix(id, "pin-"))
		d.recordPaletteRecentOnUI(id)
	case "open-inspector", "toggle-inspector", "close-inspector":
		open := id == "open-inspector" || id == "toggle-inspector" &&
			!d.canvasDrawers.inspectorOpen && !d.inspectorModalOnUI()
		if d.canvasDrawersAvailableOnUI() {
			d.setCanvasDrawerOpenOnUI(true, open)
		} else if open {
			d.openInspectorOnUI(d.inspectorScopeOnUI(), "")
		} else {
			d.closeInspectorOnUI()
			d.pageFocus.Focus()
		}
		d.recordPaletteRecentOnUI(id)
	case "add-tag", "move-rename-file":
		focus := "rename"
		switch id {
		case "add-tag":
			focus = "tag"
		}
		if d.requestPaletteInspectorOnUI(focus) {
			d.recordPaletteRecentOnUI(id)
		}
	case "compress-selection":
		d.openAssetMenuCompressionOnUI(0, d.paletteCompressionRowsOnUI(), d.inspectorUsesAssetsSelectionOnUI())
		if d.assetCompression != nil {
			d.recordPaletteRecentOnUI(id)
		}
	case "import-media":
		d.importMediaOnUI()
	case "copy-original":
		d.copyFilesOnUI()
	case "paste-media":
		if position, allowed := d.clipboardPastePositionOnUI(); allowed {
			if d.clipboardDrawerTargetOnUI() {
				d.canvasDrawers.assetsActive = true
			}
			d.pasteFilesOnUI(position)
		}
	case "open-settings":
		d.openSettingsOnUI(settingsTabRepository, id)
	case "open-appearance-settings":
		d.openSettingsOnUI(settingsTabAppearance, id)
	case "show-shortcuts":
		d.openSettingsOnUI(settingsTabKeyboard, id)
	case "toggle-focus-canvas":
		if d.toggleFocusCanvasOnUI() {
			d.recordPaletteRecentOnUI(id)
		}
	case "fit-selection":
		previous := d.cameraCommandID
		if d.fitSelectionOnUI() {
			d.trackPaletteCameraCommandOnUI(previous, id)
		}
	case "fit-all":
		previous := d.cameraCommandID
		d.fitCanvasOnUI()
		d.trackPaletteCameraCommandOnUI(previous, id)
	case "reset-zoom", "zoom-in", "zoom-out":
		if !d.canNavigateCanvasCameraOnUI() {
			return
		}
		previous := d.cameraCommandID
		viewport := d.workspace.Viewport
		switch id {
		case "reset-zoom":
			var ok bool
			viewport, ok = resetCameraViewport(viewport, d.canvasHost.Bounds())
			if !ok {
				return
			}
		case "zoom-in":
			viewport = zoomViewport(viewport, 1.2)
		case "zoom-out":
			viewport = zoomViewport(viewport, 1/1.2)
		}
		if validViewport(viewport) {
			d.changeCameraOnUI(viewport)
			d.trackPaletteCameraCommandOnUI(previous, id)
		}
	case alignCanvasHorizontal, alignCanvasVertical, arrangeCanvasSelected:
		previous := d.arrangeCommandID
		d.canvasSelectionGeometryOnUI(id)
		d.trackPaletteArrangeCommandOnUI(previous, id)
	case "auto-arrange-active":
		previous := d.arrangeCommandID
		d.arrangeCanvasOnUI()
		d.trackPaletteArrangeCommandOnUI(previous, id)
	case "select-all":
		if d.selectAllActiveSurfaceOnUI() {
			d.recordPaletteRecentOnUI(id)
		}
	case "select-all-canvas":
		d.selectAllCanvasAssetsOnUI()
		d.recordPaletteRecentOnUI(id)
	case "clear-selection":
		focusAssets := d.drawerOwnsAssetSelectionOnUI()
		d.clearActiveCanvasWorkspaceSelectionOnUI()
		if focusAssets {
			d.canvasDrawers.focus = assetsDrawerFocus
		} else if !d.canvasDrawers.inspectorVisible {
			d.canvasHost.Focus()
		}
		d.recordPaletteRecentOnUI(id)
	case "preview-selection":
		if d.openLightboxOnUI(d.selectedID) {
			d.recordPaletteRecentOnUI(id)
		}
	case "find-in-assets", "locate-selection":
		target, scope := d.selectedID, d.canvasWorkspaceScopeOnUI()
		if d.revealWorkspaceAssetOnUI(target) && id == "locate-selection" {
			if viewport, ok := d.centeredCanvasAssetViewport(scope, target); ok {
				d.changeCameraOnUI(viewport)
			}
		}
		d.recordPaletteRecentOnUI(id)
	case "show-in-folders":
		d.showInAssetFolderOnUI(d.inspector)
	case "go-to-source", "go-to-derived":
		if target := d.paletteRelationshipTarget(id); target > 0 {
			d.navigateWorkspaceAssetOnUI(target)
			d.recordPaletteRecentOnUI(id)
		}
	case "remove-selected-relationships":
		previous := d.arrangeCommandID
		if d.unlinkSelectedCanvasEdgesOnUI() {
			d.trackPaletteArrangeCommandOnUI(previous, id)
		}
	case "reverse-relationship", "remove-relationship":
		if edit := d.canvasEdgeEditActionOnUI(); edit != nil {
			previous := d.arrangeCommandID
			operation := reverseCanvasRelationship
			if id == "remove-relationship" {
				operation = unlinkCanvasRelationship
			}
			edit(operation)
			d.trackPaletteArrangeCommandOnUI(previous, id)
		}
	case "archive-selection", "unarchive-selection":
		if d.inspectorUsesAssetsSelectionOnUI() {
			if request := d.drawerAssetLifecycleRequestOnUI(id); request != nil {
				d.submitAssetLifecycleOnUI(request)
			}
		} else {
			d.startArchiveOnUI(id)
		}
	case trashAssetsAction, restoreAssetsAction, purgeAssetsAction:
		if d.inspectorUsesAssetsSelectionOnUI() {
			if request := d.drawerAssetLifecycleRequestOnUI(id); request != nil && d.trashConfirmation == nil && !d.competingTrashModalOnUI() {
				d.startTrashRequestOnUI(request)
				if d.trashConfirmation != nil && !d.drawerOwnsAssetSelectionOnUI() {
					d.trashConfirmation.assetsInspector = d.inspector
				}
			}
		} else {
			d.requestTrashActionOnUI(id)
		}
	case "rescan-repository":
		d.startPaletteRescanOnUI(id)
	case "undo", "redo":
		action := "Undo"
		if id == "redo" {
			action = "Redo"
		}
		previous := d.arrangeCommandID
		d.runRepositoryHistoryOnUI(action)
		d.trackPaletteArrangeCommandOnUI(previous, id)
	}
}

func (d *Desktop) trackPaletteCameraCommandOnUI(previous uint64, actionID string) {
	if d.cameraCommandID != 0 && d.cameraCommandID != previous {
		if d.palettePendingCamera == nil {
			d.palettePendingCamera = make(map[uint64]string)
		}
		d.palettePendingCamera[d.cameraCommandID] = actionID
		return
	}
	if d.cameraStatus == "Camera saved." {
		d.recordPaletteRecentOnUI(actionID)
	}
}

func (d *Desktop) trackPaletteArrangeCommandOnUI(previous uint64, actionID string) {
	if d.arrangeCommandID == 0 || d.arrangeCommandID == previous {
		return
	}
	if d.palettePendingArrange == nil {
		d.palettePendingArrange = make(map[uint64]string)
	}
	d.palettePendingArrange[d.arrangeCommandID] = actionID
}

func (d *Desktop) completePaletteCommandOnUI(id uint64, status commandStatus) {
	if actionID := d.palettePendingCamera[id]; actionID != "" {
		delete(d.palettePendingCamera, id)
		if status == commandSucceeded {
			d.recordPaletteRecentOnUI(actionID)
		}
	}
	if actionID := d.palettePendingArrange[id]; actionID != "" {
		delete(d.palettePendingArrange, id)
		if status == commandSucceeded {
			d.recordPaletteRecentOnUI(actionID)
		}
	}
}
