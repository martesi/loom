package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"loom/internal/service"
)

type assetLifecycleRequest struct {
	source         *WorkspaceData // UI identity only; the worker never reads through it.
	action         string
	ids            []int64
	knownCanvasIDs map[int64]bool
	purgeTargets   []service.TrashPurgeTarget
	batchTargets   []service.TrashBatchTarget
	batchRevision  uint64
	assetMenuID    int64
	menuDrawer     bool
	compression    *assetCompressionBatch
}

func (d *Desktop) assetLifecycleReadyOnUI() bool {
	return d.modeCommandID == 0 && d.assetFileActionReadyOnUI()
}

// File reveal only needs a current repository, not permission to mutate it.
func (d *Desktop) assetFileActionReadyOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.owner != nil && d.dispatcher != nil &&
		d.lightbox == nil && !d.settingsOpen && d.assetLifecycleCommandID == 0 && d.paletteRescanCommandID == 0 &&
		!d.modeReconciliationRequired && d.arrangeCommandID == 0 && !d.assetFolderMovePendingOnUI() &&
		(d.assetFolderRename == nil || !d.assetFolderRename.running)
}

func (d *Desktop) archiveTargetsOnUI(archive bool) []int64 {
	if d.hasMultipleAssetListRowsOnUI() {
		// Folders can register rows before the global catalog sees them.
		if d.assetFolder != nil {
			return nil
		}
		ids := d.visibleAssetListSelectionOnUI(d.currentVisibleAssetIDsOnUI())
		if len(ids) != 1+len(d.selectedAssetIDs) {
			return nil
		}
		rows := d.workspace.ArchivedAssets
		if archive {
			rows = d.workspace.Assets
		}
		eligible := make(map[int64]bool, len(ids))
		for _, id := range ids {
			eligible[id] = false
		}
		for _, row := range rows {
			if _, selected := eligible[row.ID]; selected {
				eligible[row.ID] = !row.Trashed
			}
		}
		return slices.DeleteFunc(ids, func(id int64) bool { return !eligible[id] })
	}
	var targets []int64
	for _, id := range append([]int64{d.selectedID}, d.selectedCanvasIDs...) {
		if id <= 0 || slices.Contains(targets, id) {
			continue
		}
		archived, found := d.paletteFindAsset(id)
		if !found || archived == archive {
			continue
		}
		switch d.page {
		case canvasPage:
			if !modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, id) {
				continue
			}
		case assetsPage:
			if !d.lifecycleAssetVisibleOnUI(id) {
				continue
			}
		default:
			continue
		}
		targets = append(targets, id)
	}
	return targets
}

func (d *Desktop) lifecycleAssetVisibleOnUI(id int64) bool {
	catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
	for _, row := range d.assetSelectionRowsOnUI() {
		if row.ID == id {
			if d.page == assetsPage && d.assetFolder != nil {
				return true
			}
			return d.pairingFilter.matches(row) && d.availabilityFilter.matches(row) && catalog.matches(row, key)
		}
	}
	return false
}

func (d *Desktop) startArchiveOnUI(action string) {
	if !d.assetLifecycleReadyOnUI() {
		return
	}
	archive := action == "archive-selection"
	ids := d.archiveTargetsOnUI(archive)
	if len(ids) == 0 {
		return
	}
	d.submitAssetLifecycleOnUI(&assetLifecycleRequest{source: d.workspace, action: action, ids: ids})
}

func assetFailureScope(action string, ids []int64) string {
	ordered := slices.Clone(ids)
	slices.Sort(ordered)
	return action + fmt.Sprint(ordered)
}

func (d *Desktop) submitAssetLifecycleOnUI(request *assetLifecycleRequest) {
	if d.modeCommandID != 0 {
		return
	}
	id, ok := d.owner.Accept(repositoryCommand{
		kind: rescanCommand, generation: d.generation, session: fmt.Sprintf("native-assets#%d", d.generation),
		targetPath: d.workspace.Repository.Path, lifecycle: request,
	})
	if !ok {
		title := "Couldn’t update assets"
		if request.action == compressAssetMenuAction {
			title = compressionFailureTitle
		}
		d.showScopedWorkspaceActionFailureOnUI(title, "The repository queue is unavailable. Try again.", assetFailureScope(request.action, request.ids))
		log.Printf("native assets failure operation=update_lifecycle action=%s cause=queue_unavailable", request.action)
	} else {
		d.assetLifecycleCommandID = id
		d.errorText = ""
	}
	d.bumpPaletteContextOnUI()
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeAssetLifecycleCommand(command repositoryCommand) (commandStatus, error) {
	request := command.lifecycle
	images := &service.ImageService{}
	var failures []error
	var canvasChange *canvasAssetChange
	var purgeCommitted bool
	var compression *assetCompressionOutcome
	switch request.action {
	case compressAssetMenuAction:
		var err error
		compression, err = runAssetCompressionBatch(command.targetPath, request.compression)
		failures = append(failures, err)
		if len(compression.affectedIDs) > 0 {
			canvasChange, err = readCanvasAssetChange(images, command.targetPath, compression.affectedIDs, request.knownCanvasIDs, service.ReadLayoutSnapshot)
			compression.refreshFailed = err != nil
			failures = append(failures, err)
		}
	case trashAssetsAction, restoreAssetsAction, purgeAssetsAction:
		switch request.action {
		case trashAssetsAction, restoreAssetsAction:
			if request.action == trashAssetsAction && len(request.batchTargets) == 1 {
				failures = append(failures, service.TrashSelectedAsset(command.targetPath, request.batchTargets[0]))
			} else if request.action == restoreAssetsAction && len(request.batchTargets) == 1 {
				failures = append(failures, service.RestoreSelectedAsset(command.targetPath, request.batchTargets[0]))
			} else if request.batchTargets != nil {
				failures = append(failures, service.SetSelectedAssetsTrashed(command.targetPath, request.batchTargets, request.action == trashAssetsAction))
			} else if request.action == trashAssetsAction {
				failures = append(failures, images.TrashImages(command.targetPath, request.ids))
			} else {
				failures = append(failures, images.RestoreImages(command.targetPath, request.ids))
			}
		case purgeAssetsAction:
			var err error
			purgeCommitted, err = service.PurgeConfirmedTrash(command.targetPath, request.purgeTargets)
			failures = append(failures, err)
		}
		var err error
		readLayout := images.GetLayoutSnapshot
		if request.batchTargets != nil {
			readLayout = service.ReadLayoutSnapshot
		}
		canvasChange, err = readCanvasAssetChange(images, command.targetPath, request.ids, request.knownCanvasIDs, readLayout)
		failures = append(failures, err)
	case retryTrashCleanupAction:
		failures = append(failures, service.RetryConfirmedTrashCleanup(command.targetPath, request.ids))
	default:
		for _, id := range request.ids {
			if err := images.SetArchived(command.targetPath, id, request.action == "archive-selection"); err != nil {
				failures = append(failures, fmt.Errorf("update archived state for asset %d: %w", id, err))
			}
		}
	}
	// Reconcile partial writes with a read-only catalog query. LoadWorkspace
	// would discover files and run unrelated trash retention during Archive.
	catalog, err := readAssetLifecycleCatalog(command.targetPath)
	if err != nil {
		failures = append(failures, err)
	}
	result := &desktopRescanPayload{lifecycle: request, lifecycleCatalog: catalog, trashCanvas: canvasChange, purgeCommitted: purgeCommitted, assetCompression: compression, err: errors.Join(failures...)}
	d.owner.setRescanResult(command.id, result)
	if result.err != nil {
		return commandFailed, result.err
	}
	return commandSucceeded, nil
}

type assetLifecycleCatalog struct {
	active, archived, trashed []service.LibraryRow
	pendingCleanup            []int64
}

func readAssetLifecycleCatalog(path string) (*assetLifecycleCatalog, error) {
	ctx := context.Background()
	active, err := service.ListImagesContext(ctx, path, service.LibraryQuery{Status: "active"})
	if err != nil {
		return nil, fmt.Errorf("refresh active assets: %w", err)
	}
	archived, err := service.ListImagesContext(ctx, path, service.LibraryQuery{Status: "archived"})
	if err != nil {
		return nil, fmt.Errorf("refresh archived assets: %w", err)
	}
	trashed, err := service.ListImagesContext(ctx, path, service.LibraryQuery{Status: "trashed", IncludeTrashPurgeTargets: true})
	if err != nil {
		return nil, fmt.Errorf("refresh Trash: %w", err)
	}
	pendingCleanup, err := service.PendingTrashCleanup(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("refresh pending Trash cleanup: %w", err)
	}
	return &assetLifecycleCatalog{active: active, archived: archived, trashed: trashed, pendingCleanup: pendingCleanup}, nil
}

func (d *Desktop) applyAssetLifecycleOutcomeOnUI(slot currentCommandOutcome) {
	d.assetLifecycleCommandID = 0
	d.owner.AcknowledgeRescanOutcome(slot.ID)
	result := slot.Outcome.Rescan
	if d.closed || d.workspace == nil || d.workspace.Repository.Path != slot.TargetPath ||
		result != nil && (result.lifecycle == nil || result.lifecycle.source != d.workspace) {
		return
	}
	var reconciliationErr error
	if result != nil {
		if result.trashCanvas != nil {
			reconciliationErr = d.installTrashCanvasOnUI(result.trashCanvas)
		} else if result.lifecycle.action == trashAssetsAction || result.lifecycle.action == restoreAssetsAction || result.lifecycle.action == purgeAssetsAction {
			reconciliationErr = errors.New("Trash update has no authoritative layout")
		}
		if result.lifecycleCatalog != nil {
			if folder := d.assetFolder; folder != nil && result.assetCompression != nil {
				syncAssetCompressionFolder(folder, d.workspace.Repository.Path, result.assetCompression.affectedIDs, result.lifecycleCatalog)
			}
			d.removeTrashedFolderRowsOnUI(result.lifecycleCatalog.trashed)
			d.installAssetLifecycleCatalogOnUI(result.lifecycleCatalog)
			if folder := d.assetFolder; folder != nil && (result.lifecycle.action == "archive-selection" || result.lifecycle.action == "unarchive-selection") {
				syncAssetFolderArchiveStates(folder.rows, result.lifecycle.ids, result.lifecycleCatalog)
			}
		}
	}
	if reconciliationErr != nil {
		d.modeReconciliationRequired = true
	}
	if d.assetCompression != nil && d.assetCompression.commandID == slot.ID {
		if err := errors.Join(slot.Outcome.Err, reconciliationErr); err != nil {
			log.Printf("loom: Assets compression: %v", err)
		}
		d.finishAssetMenuCompressionOnUI(slot, result, reconciliationErr != nil)
		d.bumpPaletteContextOnUI()
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	var failureScope string
	if result != nil {
		failureScope = assetFailureScope(result.lifecycle.action, result.lifecycle.ids)
	}
	if slot.Outcome.Status == commandSucceeded && result != nil && reconciliationErr == nil {
		d.clearWorkspaceActionFailureOnUI("Couldn’t update assets", failureScope)
		if result.lifecycle.action != retryTrashCleanupAction {
			d.recordPaletteRecentOnUI(result.lifecycle.action)
		}
	} else {
		reason := "Asset update failed. Check the asset state before trying again."
		switch {
		case errors.Is(slot.Outcome.Err, service.ErrRestoreSourceMissing):
			reason = "Assets stayed in Trash. An original file is missing."
		case errors.Is(slot.Outcome.Err, service.ErrTrashBatchScopeChanged):
			reason = "No assets changed. Select the current assets and try again."
		case errors.Is(slot.Outcome.Err, service.ErrTrashBatchImportPending):
			reason = "No assets changed. Reopen the repository to resolve the pending import."
		}
		if result != nil && result.lifecycle.action == purgeAssetsAction {
			switch {
			case result.purgeCommitted:
				reason = "Assets removed from Loom. File cleanup or refresh did not finish."
			case errors.Is(slot.Outcome.Err, service.ErrTrashPurgeScopeChanged):
				reason = "Nothing deleted. Trash changed. Select the assets and confirm again."
			default:
				reason = "Purge did not commit. Check Trash before trying again."
			}
		} else if result != nil && result.lifecycle.action == retryTrashCleanupAction {
			reason = "Cleanup is incomplete. Loom leaves changed files untouched."
		}
		d.showScopedWorkspaceActionFailureOnUI("Couldn’t update assets", reason, failureScope)
		log.Printf("native assets failure operation=update_lifecycle status=%s cause=%v", slot.Outcome.Status, errors.Join(slot.Outcome.Err, reconciliationErr))
	}
	d.bumpPaletteContextOnUI()
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func syncAssetFolderArchiveStates(folder []service.LibraryRow, ids []int64, catalog *assetLifecycleCatalog) {
	archivedStates := make(map[int64]bool, len(ids))
	for _, id := range ids {
		archivedStates[id] = false
	}
	for _, asset := range catalog.archived {
		if _, affected := archivedStates[asset.ID]; affected {
			archivedStates[asset.ID] = true
		}
	}
	for i, row := range folder {
		if archived, affected := archivedStates[row.ID]; affected {
			folder[i].Archived = archived
		}
	}
}

func (d *Desktop) installAssetLifecycleCatalogOnUI(catalog *assetLifecycleCatalog) {
	d.reconcileRetainedPostersOnUI(catalog.active, catalog.archived, catalog.trashed)
	d.workspace.Assets, d.workspace.ArchivedAssets, d.workspace.TrashedAssets = catalog.active, catalog.archived, catalog.trashed
	d.workspace.allAssets = nil
	if d.assetStatus == assetStatusAll {
		d.workspace.prepareAllAssetsOnUI()
	}
	d.workspace.PendingTrashCleanup = catalog.pendingCleanup
	if d.workspace.Canvas != nil {
		// Keep geometry, topology and camera from the current Canvas. A newer
		// layout write can finish before the UI receives this archive notice.
		archived := make(map[int64]bool, len(catalog.active)+len(catalog.archived))
		for _, image := range catalog.active {
			archived[image.ID] = false
		}
		for _, image := range catalog.archived {
			archived[image.ID] = true
		}
		canvas := *d.workspace.Canvas
		canvas.Images = slices.Clone(canvas.Images)
		for i, image := range canvas.Images {
			if value, exists := archived[image.ID]; exists {
				canvas.Images[i].Archived = value
			}
		}
		d.workspace.Canvas = &canvas
	}
	d.workspace.relations = buildRelationshipIndex(d.workspace.Canvas, d.workspace.Assets)
	d.refreshAssetCatalogOnUI()
	d.pruneDrawerAssetSelectionOnUI()
	if d.page == assetsPage {
		if d.hasAssetListSelectionOnUI() {
			d.pruneAssetListSelectionOnUI()
		} else {
			var visible []int64
			for _, id := range append([]int64{d.selectedID}, d.selectedCanvasIDs...) {
				if d.lifecycleAssetVisibleOnUI(id) {
					visible = append(visible, id)
				}
			}
			d.setCanvasSelectionOnUI(visible)
		}
		if d.preview != nil {
			d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), true, d.assetStatusVersion))
		}
	}
}

func (d *Desktop) refreshAssetCatalogOnUI() {
	active := buildAssetTagFilterCatalog(d.workspace.Assets)
	d.tagFilterKey = carryArchiveTagFilterKey(d.tagFilterCatalog, active, d.tagFilterKey)
	d.tagFilterCatalog = active
	current := active
	if d.assetStatus != assetStatusActive {
		current = buildAssetTagFilterCatalog(d.workspace.assetSnapshot(d.assetStatus))
	}
	d.assetTagFilterKey = carryArchiveTagFilterKey(d.assetTagFilterCatalog, current, d.assetTagFilterKey)
	d.assetTagFilterCatalog = current
	d.assetStatusVersion++
	d.rebuildAssetOrder()
	d.cancelPaletteAssetSearchOnUI(true)
}

func carryArchiveTagFilterKey(before, after assetTagFilterCatalog, key int) int {
	if key <= 0 || key > len(before.options) {
		return 0
	}
	name := before.options[key-1].name
	for _, option := range after.options {
		if option.name == name {
			return option.key
		}
	}
	return 0
}
