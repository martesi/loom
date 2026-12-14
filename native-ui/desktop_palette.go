package nativeui

import (
	"slices"
	"strconv"
	"strings"
)

func (d *Desktop) bumpPaletteContextOnUI() {
	d.clearAssetsPostersOnUI()
	d.paletteContextRevision++
	if d.paletteContextRevision == 0 {
		d.paletteContextRevision = 1
	}
}

func (d *Desktop) openCommandPalette() {
	d.runOnUI(d.openCommandPaletteOnUI)
}

func (d *Desktop) openCommandPaletteOnUI() {
	d.openCommandPaletteWithQueryOnUI("")
}

func (d *Desktop) openCommandPaletteWithQueryOnUI(query string) {
	if !extendedWorkspace || d.closed || d.loading || d.workspace == nil || d.palette.Open || d.lightbox != nil || d.inspectorModalOnUI() || d.trashConfirmation != nil {
		return
	}
	d.palette.Open = true
	d.paletteOpenSequence++
	d.palette.Query = query
	d.palette.AssetRepositoryID = ""
	d.palette.AssetRequestID = ""
}

// activePaletteAssets remains a workspace-snapshot helper for legacy test
// fixtures. The live @ provider uses an all-status, filter-independent query.
func (d *Desktop) activePaletteAssets() ([]PaletteAsset, map[string]int64) {
	if d.workspace == nil {
		return nil, nil
	}
	assets := make([]PaletteAsset, 0, len(d.workspace.Assets))
	assetIDs := make(map[string]int64, len(d.workspace.Assets))
	for _, row := range d.workspace.Assets {
		if row.ID <= 0 || row.Archived || row.Trashed || !d.pairingFilter.matches(row) ||
			!d.availabilityFilter.matches(row) || !d.tagFilterCatalog.matches(row, d.tagFilterKey) {
			continue
		}
		id := strconv.FormatInt(row.ID, 10)
		assets = append(assets, PaletteAsset{
			ID: id, FileName: row.FileName, FilePath: row.FilePath,
			Tags: append([]string(nil), row.Tags...),
		})
		assetIDs[id] = row.ID
		if len(assets) > commandPaletteMaxResults {
			break
		}
	}
	return assets, assetIDs
}

func (d *Desktop) renderCommandPalette() {
	if !d.palette.Open {
		return
	}
	data, actions := d.commandPaletteSourceOnUI(d.palette.Query)
	CommandPalette(&d.palette, data, actions)
}

func (d *Desktop) commandPaletteSourceOnUI(query string) (CommandPaletteData, CommandPaletteActions) {
	d.palette.Query = query
	if d.paletteContextRevision == 0 {
		d.paletteContextRevision = 1
	}
	actions := slices.DeleteFunc(nativePaletteCatalog(d), func(action CommandAction) bool { return !action.Enabled })
	boundedQuery, queryTooLong := boundedPaletteInput(d.palette.Query)
	assetMode := !queryTooLong && strings.HasPrefix(strings.TrimSpace(boundedQuery), "@")
	assetQuery := paletteQuery(boundedQuery)
	assetRepositoryID := ""
	assetRequestID := ""
	var assets []PaletteAsset
	assetIDs := map[string]int64{}
	assetsTotal := 0
	assetsLoading, assetsError := false, ""
	if assetMode && d.workspace != nil {
		d.syncPaletteAssetSearchOnUI(assetQuery)
		search := &d.paletteAssetSearch
		assetRepositoryID = d.workspace.Repository.Path
		assetRequestID = "palette-assets-" + strconv.FormatUint(search.requestID, 10)
		assets, assetIDs, assetsTotal = search.assets, search.assetIDs, search.total
		assetsLoading, assetsError = search.loading, search.errorText
	} else {
		d.cancelPaletteAssetSearchOnUI(false)
	}
	d.palette.AssetRepositoryID = assetRepositoryID
	d.palette.AssetRequestID = assetRequestID
	generation, contextRevision := d.generation, d.paletteContextRevision
	requestID := d.paletteAssetSearch.requestID
	return CommandPaletteData{
		OwnerGeneration:         contextRevision,
		OwnerGenerationRequired: true,
		Actions:                 actions,
		Assets:                  assets,
		AssetResultTotal:        assetsTotal,
		AssetRepositoryID:       assetRepositoryID,
		AssetQuery:              assetQuery,
		AssetRequestID:          assetRequestID,
		RecentIDs:               eligibleRecentPaletteIDs(actions, d.paletteRecentIDs),
		AssetsLoading:           assetsLoading,
		AssetsError:             assetsError,
		Notice:                  d.paletteNotice(),
	}, CommandPaletteActions{
		CurrentOwnerGeneration: func() uint64 { return d.paletteContextRevision },
		Dismiss: func() {
			d.paletteDismissedFromHeader = d.paletteFromHeader
			d.cancelPaletteAssetSearchOnUI(false)
			if d.paletteFromHeader {
				d.commandButtonFocus.Focus()
				d.paletteFromHeader = false
			}
		},
		Run: func(action CommandAction) {
			d.runPaletteActionOnUI(action.ID)
			if action.ID == "show-commands" && d.palette.Open {
				d.palette.Query = ""
				d.recordPaletteRecentOnUI(action.ID)
			}
		},
		ChooseAsset: func(asset PaletteAsset) {
			id, found := assetIDs[asset.ID]
			if !found || d.closed || d.loading || d.workspace == nil || d.generation != generation ||
				d.paletteContextRevision != contextRevision || d.workspace.Repository.Path != assetRepositoryID ||
				d.paletteAssetSearch.requestID != requestID {
				return
			}
			d.navigateWorkspaceAssetOnUI(id)
		},
		RetryAssets: func() { d.retryPaletteAssetSearchOnUI() },
	}
}

func (d *Desktop) paletteNotice() string {
	if d.paletteRescanPending {
		return "Rescanning repository and refreshing the current workspace…"
	}
	if d.paletteRescanError != "" {
		return "Repository rescan failed: " + d.paletteRescanError
	}
	return ""
}

func (d *Desktop) resetCommandPalette() {
	d.cancelPaletteAssetSearchOnUI(true)
	d.palette = CommandPaletteState{}
	d.paletteFromHeader = false
	d.bumpPaletteContextOnUI()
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
	case "add-tag", "save-prompt", "move-rename-file":
		focus := "rename"
		switch id {
		case "add-tag":
			focus = "tag"
		case "save-prompt":
			focus = "prompt"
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
	case "open-prompt-library":
		d.palettePendingPromptRecent = true
		d.promptLibraryReturnToCommand = d.paletteDismissedFromHeader
		d.paletteDismissedFromHeader = false
		d.openPromptLibraryOnUI()
	case "open-settings":
		d.openSettingsOnUI(settingsTabAppearance, id)
	case "open-appearance-settings":
		d.openSettingsOnUI(settingsTabAppearance, id)
	case "show-shortcuts":
		d.openSettingsOnUI(settingsTabKeyboard, id)
	case "show-commands":
		d.openCommandPaletteWithQueryOnUI(">")
	case "search-assets":
		d.openCommandPaletteWithQueryOnUI("@")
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
