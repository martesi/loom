package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"loom/internal/service"
)

type archiveRequest struct {
	source  *WorkspaceData // UI identity only; the worker never reads through it.
	action  string
	ids     []int64
	archive bool
}

func (d *Desktop) archiveReadyOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.owner != nil && d.dispatcher != nil &&
		d.lightbox == nil && !d.settingsOpen && d.archiveCommandID == 0 && d.paletteRescanCommandID == 0 &&
		!d.modeReconciliationRequired
}

func (d *Desktop) archiveTargetsOnUI(archive bool) []int64 {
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
			if !d.archiveAssetVisibleOnUI(id) {
				continue
			}
		default:
			continue
		}
		targets = append(targets, id)
	}
	return targets
}

func (d *Desktop) archiveAssetVisibleOnUI(id int64) bool {
	catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
	for _, row := range d.workspace.assetSnapshot(d.assetStatus) {
		if row.ID == id {
			return d.pairingFilter.matches(row) && d.availabilityFilter.matches(row) && catalog.matches(row, key)
		}
	}
	return false
}

func (d *Desktop) startArchiveOnUI(action string) {
	if !d.archiveReadyOnUI() {
		return
	}
	archive := action == "archive-selection"
	ids := d.archiveTargetsOnUI(archive)
	if len(ids) == 0 {
		return
	}
	request := &archiveRequest{
		source: d.workspace, action: action, ids: ids, archive: archive,
	}
	id, ok := d.owner.Accept(repositoryCommand{
		kind: rescanCommand, generation: d.generation, session: fmt.Sprintf("native-archive#%d", d.generation),
		targetPath: d.workspace.Repository.Path, archive: request,
	})
	if !ok {
		d.errorText = "Archive update failed: repository queue is unavailable. Try again."
	} else {
		d.archiveCommandID = id
		d.errorText = ""
	}
	d.bumpPaletteContextOnUI()
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeArchiveCommand(command repositoryCommand) (commandStatus, error) {
	request := command.archive
	images := &service.ImageService{}
	var failures []error
	for _, id := range request.ids {
		if err := images.SetArchived(command.targetPath, id, request.archive); err != nil {
			failures = append(failures, fmt.Errorf("update archived state for asset %d: %w", id, err))
		}
	}
	// Reconcile partial writes with a read-only catalog query. LoadWorkspace
	// would discover files and run unrelated trash retention during Archive.
	catalog, err := readArchiveCatalog(command.targetPath)
	if err != nil {
		failures = append(failures, err)
	}
	result := &desktopRescanPayload{archive: request, archiveCatalog: catalog, err: errors.Join(failures...)}
	d.owner.setRescanResult(command.id, result)
	if result.err != nil {
		return commandFailed, result.err
	}
	return commandSucceeded, nil
}

type archiveCatalog struct {
	active, archived []service.LibraryRow
}

func readArchiveCatalog(path string) (*archiveCatalog, error) {
	ctx := context.Background()
	active, err := service.ListImagesContext(ctx, path, service.LibraryQuery{Status: "active"})
	if err != nil {
		return nil, fmt.Errorf("refresh active assets: %w", err)
	}
	archived, err := service.ListImagesContext(ctx, path, service.LibraryQuery{Status: "archived"})
	if err != nil {
		return nil, fmt.Errorf("refresh archived assets: %w", err)
	}
	return &archiveCatalog{active: active, archived: archived}, nil
}

func (d *Desktop) applyArchiveOutcomeOnUI(slot currentCommandOutcome) {
	d.archiveCommandID = 0
	d.owner.AcknowledgeRescanOutcome(slot.ID)
	result := slot.Outcome.Rescan
	if d.closed || d.workspace == nil || d.workspace.Repository.Path != slot.TargetPath ||
		result != nil && (result.archive == nil || result.archive.source != d.workspace) {
		return
	}
	if result != nil && result.archiveCatalog != nil {
		d.installArchiveMetadataOnUI(result.archiveCatalog)
	}
	if slot.Outcome.Status == commandSucceeded && result != nil {
		d.recordPaletteRecentOnUI(result.archive.action)
	} else {
		d.errorText = "Archive update failed. Check the asset state before trying again."
		log.Printf("native assets failure operation=update_archive status=%s cause=%v", slot.Outcome.Status, slot.Outcome.Err)
	}
	d.bumpPaletteContextOnUI()
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) installArchiveMetadataOnUI(catalog *archiveCatalog) {
	d.workspace.Assets, d.workspace.ArchivedAssets = catalog.active, catalog.archived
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
	active := buildAssetTagFilterCatalog(d.workspace.Assets)
	d.tagFilterKey = carryArchiveTagFilterKey(d.tagFilterCatalog, active, d.tagFilterKey)
	d.tagFilterCatalog = active
	current := active
	if d.assetStatus == assetStatusArchived {
		current = buildAssetTagFilterCatalog(d.workspace.ArchivedAssets)
	}
	d.assetTagFilterKey = carryArchiveTagFilterKey(d.assetTagFilterCatalog, current, d.assetTagFilterKey)
	d.assetTagFilterCatalog = current
	d.assetStatusVersion++
	d.rebuildAssetOrder()
	if d.page == assetsPage {
		var visible []int64
		for _, id := range append([]int64{d.selectedID}, d.selectedCanvasIDs...) {
			if d.archiveAssetVisibleOnUI(id) {
				visible = append(visible, id)
			}
		}
		d.setCanvasSelectionOnUI(visible)
		if d.preview != nil {
			d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), true, d.assetStatusVersion))
		}
	}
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
