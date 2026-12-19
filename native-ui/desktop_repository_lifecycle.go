package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"loom/internal/repoapp"
	"loom/internal/service"
)

var errRepositoryNavigationQueueUnavailable = errors.New("repository navigation queue is unavailable")

type desktopLoad func(context.Context) (*WorkspaceData, []repoapp.Repository, error)

func (d *Desktop) changeCamera(viewport service.Viewport) {
	d.runOnUI(func() { d.changeCameraOnUI(viewport) })
}

func (d *Desktop) backToRecent() {
	d.runOnUI(d.backToRecentOnUI)
}

func (d *Desktop) backToRecentOnUI() {
	// The command owner drains its own FIFO before navigation. Work in
	// separate native queues must also finish before releasing the registry
	// claim, or a new window could write over an accepted save.
	if d.claimRepositoryWindow != nil && d.workspace != nil && d.pendingBackgroundWork() {
		d.showWorkspaceActionFailureOnUI("Couldn’t open Recent", "Wait for repository work to finish, then open Recent.")
		if d.dispatcher != nil {
			d.deferUIEffect(d.dispatcher.Invalidate)
		}
		return
	}
	d.startNavigationOnUI(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		recent, err := d.repositories.ListRecent()
		return nil, recent, err
	}, navigationTransition{kind: navigationBackToRecent})
}

func (d *Desktop) startLoad(load desktopLoad) {
	d.runOnUI(func() { d.startLoadOnUI(load) })
}

func (d *Desktop) startLoadOnUI(load desktopLoad) {
	d.startNavigationOnUI(load, navigationTransition{kind: navigationReplace})
}

func (d *Desktop) startNavigation(load desktopLoad, transition navigationTransition) {
	d.runOnUI(func() { d.startNavigationOnUI(load, transition) })
}

func (d *Desktop) startNavigationOnUI(load desktopLoad, transition navigationTransition) {
	if d.closed {
		return
	}
	if d.nativeFileBatch != nil && transition.kind != navigationNativeMediaImport {
		d.finishNativeFileBatchOnUI(d.nativeFileBatch)
	}
	d.cancelCanvasModePrecomputeOnUI()
	d.repoSwitcherOpen = false
	d.cancelPaletteRescanOnUI()
	d.dismissLightboxOnUI()
	if d.lightboxPreview != nil {
		d.deferUIEffect(d.lightboxPreview.setRepository(""))
	}
	if transition.kind != navigationNativeMediaImport {
		d.resetAssetFolderOnUI()
	} else {
		d.cancelAssetFolderRevealOnUI()
	}
	d.trashConfirmation = nil
	d.filterNotice = ""
	d.arrangeStatus = ""
	if d.owner != nil && d.workspace != nil {
		cameraMatchesWorkspace := d.cameraCommandPath == d.workspace.Repository.Path
		if cameraMatchesWorkspace && d.cameraCommandID != 0 {
			cameraSlot := d.owner.CurrentCameraOutcome()
			if cameraSlot.ID == d.cameraCommandID && cameraSlot.Terminal {
				d.applyCameraOutcomeOnUI(cameraSlot.Outcome)
			}
		}
		if cameraMatchesWorkspace && strings.HasPrefix(d.cameraStatus, "Camera not saved:") {
			navigationSlot := d.owner.CurrentNavigationOutcome()
			d.stateMu.Lock()
			activeID := d.activeID
			d.stateMu.Unlock()
			if navigationSlot.ID == activeID && navigationSlot.ID != 0 && navigationSlot.Terminal {
				d.applyNavigationOutcomeOnUI(navigationSlot)
			}
			return
		}
	}
	if d.owner != nil {
		d.startOwnedNavigation(load, transition)
		return
	}
	d.filterNotice = ""
	d.bumpPaletteContextOnUI()
	ctx, generation := d.beginOperation()
	d.loading = true
	d.clearPostersOnUI()
	d.errorText = ""
	if d.dispatcher == nil {
		workDone := d.trackNoOwnerWork()
		if workDone == nil {
			return
		}
		defer workDone()
		var workspace *WorkspaceData
		var recent []repoapp.Repository
		var err error
		d.runOutsideUI(func() {
			workspace, recent, err = d.runOperation(ctx, load)
		})
		d.finishNavigationOnUI(&desktopNavigationResult{
			transition: transition, generation: generation,
			payload: desktopNavigationPayload{workspace: workspace, recent: recent, err: err},
		})
		return
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		return
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
	go func() {
		defer workDone()
		workspace, recent, err := d.runOperation(ctx, load)
		d.dispatch(generation, func() {
			d.finishNavigationOnUI(&desktopNavigationResult{
				transition: transition, generation: generation,
				payload: desktopNavigationPayload{workspace: workspace, recent: recent, err: err},
			})
		})
	}()
}

func (d *Desktop) startOwnedNavigation(load desktopLoad, transition navigationTransition) {
	d.stateMu.Lock()
	if d.closed {
		d.stateMu.Unlock()
		return
	}
	generation := d.generation + 1
	previousID, previousCancel := d.activeID, d.cancel
	d.stateMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	dependsOn := uint64(0)
	if d.workspace != nil {
		dependsOn = d.pendingCameraCommandID(d.workspace.Repository.Path)
	}
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: navigateCommand, generation: generation, session: fmt.Sprintf("native-navigation#%d", generation),
		ctx: ctx, load: load,
		navigation: transition, dependsOn: dependsOn,
	})
	if !accepted {
		d.deferUIEffect(cancel)
		if dependsOn != 0 {
			cameraSlot := d.owner.CurrentCameraOutcome()
			if cameraSlot.ID == dependsOn && cameraSlot.Terminal && cameraSlot.Outcome.Status != commandSucceeded {
				d.applyCameraOutcomeOnUI(cameraSlot.Outcome)
				return
			}
		}
		queueErr := errRepositoryNavigationQueueUnavailable
		switch transition.kind {
		case navigationSwitch:
			d.setRepositorySwitchError(queueErr)
		case navigationNativeMediaImport:
			d.reportNativeMediaImportFailureOnUI(queueErr)
		case navigationBackToRecent:
			d.reportRepositoryActionFailureOnUI("Couldn’t open Recent", queueErr)
		default:
			d.reportRepositoryActionFailureOnUI("Couldn’t open repository", queueErr)
		}
		return
	}
	d.stateMu.Lock()
	if d.closed {
		d.stateMu.Unlock()
		d.deferUIEffect(cancel)
		d.deferUIEffect(func() { d.owner.Cancel(id) })
		return
	}
	d.generation = generation
	d.activeID = id
	d.cancel = cancel
	d.stateMu.Unlock()
	if previousCancel != nil {
		d.deferUIEffect(previousCancel)
	}
	if previousID != 0 {
		d.deferUIEffect(func() { d.owner.Cancel(previousID) })
	}
	d.filterNotice = ""
	d.bumpPaletteContextOnUI()
	d.loading = true
	d.clearPostersOnUI()
	d.errorText = ""
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) runOperation(ctx context.Context, load desktopLoad) (*WorkspaceData, []repoapp.Repository, error) {
	d.operationMu.Lock()
	defer d.operationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return load(ctx)
}

func (d *Desktop) finishNavigation(result *desktopNavigationResult) {
	d.runOnUI(func() { d.finishNavigationOnUI(result) })
}

func (d *Desktop) finishNavigationOnUI(result *desktopNavigationResult) {
	if result == nil {
		return
	}
	if !d.isCurrent(result.generation) {
		return
	}
	d.deferUIEffect(d.finishNavigationResultOnUI(result))
}

func (d *Desktop) finishNavigationResultOnUI(result *desktopNavigationResult) context.CancelFunc {
	generation := result.generation
	workspace, recent, err := result.payload.workspace, result.payload.recent, result.payload.err
	if !d.isCurrent(generation) {
		return nil
	}
	operationCancel := d.endOperation(generation)
	d.loading = false
	d.canvasMarquee = nil
	if workspace != nil {
		d.modeReconciliationRequired = false
		d.modeRetry = modeGeometryRetryState{}
		d.modeCommandRetry = false
		d.modeStatus = ""
		repositoryChanged := d.workspace == nil || d.workspace.Repository.Path != workspace.Repository.Path
		if repositoryChanged {
			d.clearWorkspaceActionFailureOnUI(cameraFailureTitle)
			d.resetRetainedPostersOnUI()
			d.canvasDismissedNotice = ""
			d.canvasDrawers = canvasDrawerState{}
			d.repositorySessionID++
			d.lightboxInfoOpen = false
		}
		pendingCameraID := uint64(0)
		pendingCameraViewport := service.Viewport{}
		pendingCameraStatus := ""
		if !repositoryChanged {
			pendingCameraID = d.pendingCameraCommandID(workspace.Repository.Path)
			if pendingCameraID != 0 {
				pendingCameraViewport = d.workspace.Viewport
				pendingCameraStatus = d.cameraStatus
			}
		}
		cameraFailure := ""
		if !repositoryChanged && strings.HasPrefix(d.cameraStatus, "Camera not saved:") {
			cameraFailure = d.cameraStatus
		}
		if !repositoryChanged && d.cameraCommandID != 0 && d.cameraCommandPath == workspace.Repository.Path && d.owner != nil {
			if outcome, ok := d.owner.Outcome(d.cameraCommandID); ok && (outcome.Status == commandFailed || outcome.Status == commandUnknown) {
				cameraFailure = cameraNotSavedMessage(outcome)
			}
		}
		if repositoryChanged {
			d.resetAssetListSelectionOnUI()
			d.selectedCanvasEdges = nil
			d.filterNotice = ""
			d.arrangeStatus = ""
			d.modeStatus = ""
			d.selectedID = 0
			d.selectedCanvasIDs = nil
			d.assetStatus = assetStatusActive
			d.assetTagFilterKey = 0
			d.savedAssetTag = nil
			d.pairingFilter = pairingAll
			d.availabilityFilter = availabilityAllActive
			d.page = canvasPage
			d.assetSort = assetsNewestFirst
			d.assetSearch = ""
			d.focusAssetSearch = false
			d.previewStatus = previewViewState{Kind: previewViewIdle}
			d.clearPreviewBitmap()
		}
		if !repositoryChanged {
			workspace.restoredView = workspace.Mode == d.workspace.Mode && d.workspace.restoredView
			workspace.restoredEdit = nil
			if workspace.Mode == d.workspace.Mode {
				workspace.restoredEdit = d.workspace.restoredEdit
				workspace.canvasEditPoses = d.workspace.canvasEditPoses
			}
			if imported := workspace.nativeMediaImport; imported != nil {
				preserveSettingsChangedDuringRescan(workspace, d.workspace, nil, nil)
				if imported.editStage != nil {
					if workspace.Mode != d.workspace.Mode {
						err = fmt.Errorf("%w: Canvas mode changed during import", errNativeImportStage)
					} else if stageErr := workspace.stageEditPaste(imported); stageErr != nil {
						err = fmt.Errorf("%w: %w", errNativeImportStage, stageErr)
					}
				}
			}
		}
		d.assetStatusVersion++
		d.reconcileRetainedPostersOnUI(workspace.Assets, workspace.ArchivedAssets, workspace.TrashedAssets)
		d.workspace = workspace
		if d.assetStatus == assetStatusAll {
			workspace.prepareAllAssetsOnUI()
		}
		if pendingCameraID != 0 {
			if pendingCameraViewport != workspace.Viewport {
				workspace.ViewportSaved = false
			}
			workspace.Viewport = pendingCameraViewport
		}
		d.bumpPaletteContextOnUI()
		if pendingCameraID != 0 {
			d.cameraStatus = pendingCameraStatus
		} else {
			d.cameraStatus = cameraFailure
		}
		if d.cameraStatus == "" {
			d.cameraStatus = "Camera ready."
			if workspace.ViewportSaved {
				d.cameraStatus = "Camera saved."
			}
		}
		if pendingCameraID == 0 {
			d.cameraCommandID = 0
			d.cameraCommandPath = ""
		}
		d.tagFilterKey, d.assetTagFilterKey = 0, 0
		d.tagFilterCatalog, d.assetTagFilterCatalog = buildAssetTagFilterCatalog(nil), buildAssetTagFilterCatalog(nil)
		d.requestAssetTagCatalogOnUI()
		d.rebuildAssetOrder()
		if !repositoryChanged {
			d.reconcileSelectionAfterReload(workspace)
		}
		d.installNativeMediaImportOnUI(workspace.nativeMediaImport)
		workspace.nativeMediaImport = nil
		if d.preview != nil {
			path := workspace.Repository.Path
			if repositoryChanged {
				if done := d.trackNoOwnerWork(); done != nil {
					go func() {
						defer done()
						if err := service.PruneNativePreviewDiskCache(context.Background(), path); err != nil {
							log.Printf("loom: apply preview cache disk budget on open: %v", err)
						}
					}()
				}
			}
			d.deferUIEffect(d.preview.setRepository(path))
			d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), d.page == assetsPage, d.assetStatusVersion))
			if d.selectedID > 0 && d.page == assetsPage {
				d.previewStatus = previewViewState{Kind: previewViewLoading}
			}
		}
	}
	if recent != nil {
		d.recent = recent
		d.setRecentWarning(err)
		// A non-nil list means configuration loaded. Per-repository errors
		// are warnings, even when every entry was skipped.
		err = nil
		if workspace == nil && result.transition.kind == navigationBackToRecent {
			d.clearWorkspaceForRecent()
		}
	}
	if workspace != nil && workspace.openRecentWarning != nil {
		d.setRecentWarning(workspace.openRecentWarning)
		workspace.openRecentWarning = nil
	}
	if changed := d.repositoryWindowChanged; changed != nil {
		var repository repoapp.Repository
		if d.workspace != nil {
			repository = d.workspace.Repository
		}
		d.deferUIEffect(func() { changed(repository) })
	}
	if err != nil {
		d.rebindModeRetryAfterFailedNavigation(generation)
		d.restoreWorkspacePreview()
		switch result.transition.kind {
		case navigationSwitch:
			d.setRepositorySwitchError(err)
		case navigationNativeMediaImport:
			d.reportNativeMediaImportFailureOnUI(err)
		case navigationBackToRecent:
			d.reportRepositoryActionFailureOnUI("Couldn’t open Recent", err)
		default:
			d.reportRepositoryActionFailureOnUI("Couldn’t open repository", err)
		}
		return operationCancel
	}
	d.errorText = ""
	return operationCancel
}

func (d *Desktop) rebindModeRetryAfterFailedNavigation(generation uint64) {
	if d.workspace == nil || d.modeRetry.Path != d.workspace.Repository.Path ||
		(d.modeRetry.Target != string(workspaceToolbarView) && d.modeRetry.Target != string(workspaceToolbarEdit)) {
		d.modeRetry = modeGeometryRetryState{}
		return
	}
	d.modeRetry.Generation = generation
}

func (d *Desktop) reconcileSelectionAfterReload(workspace *WorkspaceData) {
	d.selectedCanvasEdges = nil
	d.pruneCanvasSelectionOnUI()
	d.pruneAssetListSelectionOnUI()
	if d.selectedID <= 0 {
		return
	}
	selected := false
	switch d.page {
	case assetsPage:
		selected = d.selectedAssetMatchesFilters()
	case canvasPage:
		selected = modeCanvasContains(workspace.Canvas, workspace.Mode, d.selectedID)
	default:
		return
	}
	if selected {
		return
	}
	d.selectedID = 0
	d.selectedCanvasIDs = nil
	d.previewStatus = previewViewState{Kind: previewViewIdle}
	d.clearPreviewBitmap()
}

func (d *Desktop) clearWorkspaceForRecent() {
	d.cancelAssetTagCatalogOnUI()
	d.focusCanvas = false
	d.resetAssetListSelectionOnUI()
	d.selectedCanvasEdges = nil
	if d.workspace != nil {
		d.repositorySessionID++
	}
	d.filterNotice = ""
	d.arrangeStatus = ""
	d.modeStatus = ""
	d.modeReconciliationRequired = false
	d.modeRetry = modeGeometryRetryState{}
	d.modeCommandRetry = false
	d.assetStatus = assetStatusActive
	d.assetStatusVersion++
	d.assetSort = assetsNewestFirst
	d.assetSearch = ""
	d.focusAssetSearch = false
	if d.preview != nil {
		d.deferUIEffect(d.preview.setRepository(""))
	}
	d.previewStatus = previewViewState{Kind: previewViewIdle}
	d.clearPreviewBitmap()
	d.resetRetainedPostersOnUI()
	d.workspace = nil
	d.cameraCommandID = 0
	d.cameraCommandPath = ""
	d.cameraStatus = ""
	d.rebuildAssetOrder()
	d.selectedID = 0
	d.selectedCanvasIDs = nil
	d.canvasPointer = canvasPointerGesture{}
	d.pairingFilter = pairingAll
	d.availabilityFilter = availabilityAllActive
	d.tagFilterKey = 0
	d.assetTagFilterKey = 0
	d.savedAssetTag = nil
	d.tagFilterCatalog = assetTagFilterCatalog{}
	d.assetTagFilterCatalog = assetTagFilterCatalog{}
	d.page = canvasPage
	d.errorText = ""
}

func (d *Desktop) setRepositorySwitchError(err error) {
	category := repositorySwitchErrorCategory(err)
	log.Printf("native repository failure operation=repository_switch category=%s", category)
	if isOnlyContextCancellation(err) {
		return
	}
	reason := repositoryActionFailureReason(err) + " The current repository remains open."
	d.showWorkspaceActionFailureOnUI("Repository switch failed", d.withUnsavedCameraReason(reason))
}

func (d *Desktop) reportRepositoryActionFailureOnUI(title string, err error) {
	if isOnlyContextCancellation(err) {
		return
	}
	log.Printf("native repository failure action=%q cause=%v", title, err)
	reason := repositoryActionFailureReason(err)
	if title == "Couldn’t open Recent" || title == "Couldn’t open repository" {
		reason = d.withUnsavedCameraReason(reason)
	}
	d.showWorkspaceActionFailureOnUI(title, reason)
}

func repositoryActionFailureReason(err error) string {
	switch {
	case errors.Is(err, errRepositoryWindowClosing):
		return "The repository window is still closing. Try again."
	case errors.Is(err, errRepositoryNavigationQueueUnavailable):
		return "The repository queue is unavailable. Try again."
	}
	switch repositorySwitchErrorCategory(err) {
	case "missing":
		return "The repository or one of its files is unavailable. Check its location and try again."
	case "permission":
		return "Check the repository permissions and try again."
	default:
		return "Try again."
	}
}

func repositorySwitchErrorCategory(err error) string {
	if errors.Is(err, errRepositoryNavigationQueueUnavailable) {
		return "busy"
	}
	return classifyPreviewError(err).String()
}

func (d *Desktop) restoreWorkspacePreview() {
	if d.workspace == nil || d.preview == nil {
		return
	}
	d.deferUIEffect(d.preview.setRepository(d.workspace.Repository.Path))
	d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), d.page == assetsPage, d.assetStatusVersion))
}

func (d *Desktop) beginOperation() (context.Context, uint64) {
	if d.inspector != nil && d.inspector.move != nil {
		d.closeInspectorOnUI()
	}
	d.stateMu.Lock()
	previousCancel := d.cancel
	d.activeID = 0
	d.generation++
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	generation := d.generation
	d.stateMu.Unlock()
	if previousCancel != nil {
		d.deferUIEffect(previousCancel)
	}
	return ctx, generation
}

func (d *Desktop) endOperation(generation uint64) context.CancelFunc {
	d.stateMu.Lock()
	var cancel context.CancelFunc
	if d.generation == generation {
		d.activeID = 0
		cancel = d.cancel
		d.cancel = nil
	}
	d.stateMu.Unlock()
	return cancel
}

func (d *Desktop) isCurrent(generation uint64) bool {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	return !d.closed && d.generation == generation
}

func (d *Desktop) dispatch(generation uint64, update func()) {
	d.stateMu.Lock()
	closed, dispatcher := d.closed, d.dispatcher
	d.stateMu.Unlock()
	if closed || dispatcher == nil {
		return
	}
	if !d.isCurrent(generation) {
		return
	}
	dispatcher.Dispatch(func() {
		d.runOnUI(func() {
			if d.isCurrent(generation) {
				update()
			}
		})
	})
}
