package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"runtime"

	"loom/internal/repoapp"
	"loom/internal/service"
)

const cacheInvalidateAction = "invalidate-cache"

type paletteRescanOperation func(context.Context, string) (int, error)

type desktopRescanPayload struct {
	lifecycle        *assetLifecycleRequest
	lifecycleCatalog *assetLifecycleCatalog
	trashCanvas      *canvasAssetChange
	purgeCommitted   bool
	assetCompression *assetCompressionOutcome
	requestID        uint64
	actionID         string
	count            int
	workspace        *WorkspaceData
	err              error
}

var errRepositoryRescanQueueUnavailable = errors.New("repository rescan queue is unavailable")

func (d *Desktop) invalidateCacheActionOnUI() func() {
	if _, supported := previewPlatformState(runtime.GOOS); !supported {
		return nil
	}
	if folder := d.assetFolder; folder != nil && folder.pending {
		return nil
	}
	return func() {
		if folder := d.assetFolder; folder == nil || !folder.pending {
			d.startPaletteRescanOnUI(cacheInvalidateAction)
		}
	}
}

func (d *Desktop) startPaletteRescanOnUI(actionID string) {
	if d.closed || d.loading || d.workspace == nil || d.dispatcher == nil || d.owner == nil ||
		d.paletteRescanPending || d.paletteRescanCommandID != 0 || d.assetLifecycleCommandID != 0 || d.modeCommandID != 0 {
		return
	}
	path, generation := d.workspace.Repository.Path, d.generation
	d.rescanSettingsSeq = copySettingSequences(d.settingsWorkspaceSequence)
	repository := d.workspace.Repository
	d.paletteRescanRequest++
	requestID := d.paletteRescanRequest
	ctx, cancel := context.WithCancel(context.Background())
	d.paletteRescanPending = true
	d.paletteRescanError = ""
	if actionID == cacheInvalidateAction {
		d.clearWorkspaceActionFailureOnUI("Couldn’t invalidate the preview cache")
	} else {
		d.clearWorkspaceActionFailureOnUI("Repository rescan failed")
	}
	d.errorText = ""
	d.settingsSnapshot.Feedback = ""
	d.bumpPaletteContextOnUI()
	rescan := d.paletteRescan
	if actionID == cacheInvalidateAction {
		rescan = (&service.ImageService{}).InvalidateRegisteredRenditionsContext
	} else if rescan == nil {
		rescan = (&service.ImageService{}).RescanNativeRepositoryContext
	}
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: rescanCommand, generation: generation,
		session: fmt.Sprintf("native-rescan#%d", requestID),
		ctx:     ctx, targetPath: path, rescan: rescan,
		rescanLoad: func(ctx context.Context) (*WorkspaceData, error) {
			if actionID == cacheInvalidateAction {
				return readRegisteredWorkspace(ctx, repository)
			}
			return LoadWorkspaceContext(ctx, repository)
		},
		rescanRequestID: requestID, rescanActionID: actionID,
	})
	if !accepted {
		cancel()
		d.paletteRescanPending = false
		d.reportRescanFailureOnUI(actionID == cacheInvalidateAction, errRepositoryRescanQueueUnavailable)
		d.settingsSnapshot.BusyOperation = ""
		d.bumpPaletteContextOnUI()
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.paletteRescanCancel = cancel
	d.paletteRescanCommandID = id
	d.cacheInvalidating = actionID == cacheInvalidateAction
	d.settingsSnapshot.BusyOperation = "rescan"
	if d.cacheInvalidating {
		d.settingsSnapshot.BusyOperation = "invalidate"
		d.resetRetainedPostersOnUI()
		d.clearPreviewBitmap()
		if d.selectedID > 0 && d.page == assetsPage {
			d.previewStatus = previewViewState{Kind: previewViewLoading}
		}
		// Closing the old preview sessions fences decoded pixels and cancels
		// outstanding requests before the refreshed workspace is published.
		if d.preview != nil {
			d.deferUIEffect(d.preview.setRepository(""))
		}
		if d.lightboxPreview != nil {
			d.deferUIEffect(d.lightboxPreview.setRepository(""))
		}
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) applyRescanOutcomeOnUI(slot currentCommandOutcome) {
	defer func() {
		if d.owner != nil {
			d.owner.AcknowledgeRescanOutcome(slot.ID)
		}
		if d.paletteRescanCommandID == slot.ID {
			d.paletteRescanCommandID = 0
		}
	}()
	payload := slot.Outcome.Rescan
	if payload == nil {
		payload = &desktopRescanPayload{
			requestID: d.paletteRescanRequest,
			err:       slot.Outcome.Err,
		}
	}
	d.finishPaletteRescanOnUI(
		payload.requestID, payload.actionID,
		repoapp.Repository{Path: slot.TargetPath}, slot.Generation,
		payload.workspace, payload.err, payload.count,
	)
}

func (d *Desktop) executePaletteRescanCommand(command repositoryCommand) (commandStatus, error) {
	result := &desktopRescanPayload{
		requestID: command.rescanRequestID,
		actionID:  command.rescanActionID,
	}
	if command.ctx == nil || command.rescan == nil || command.rescanLoad == nil {
		result.err = fmt.Errorf("repository rescan is missing its operation or workspace loader")
	} else {
		result.count, result.err = command.rescan(command.ctx, command.targetPath)
		if result.err == nil {
			if err := command.ctx.Err(); err != nil {
				result.err = err
			} else {
				result.workspace, result.err = command.rescanLoad(command.ctx)
			}
		}
	}
	if d.owner != nil {
		d.owner.setRescanResult(command.id, result)
	}
	if result.err == nil {
		return commandSucceeded, nil
	}
	if command.ctx != nil && command.ctx.Err() != nil && isOnlyContextCancellation(result.err) {
		return commandCanceled, result.err
	}
	return commandFailed, result.err
}

func (d *Desktop) finishPaletteRescanOnUI(
	requestID uint64,
	actionID string,
	repository repoapp.Repository,
	generation uint64,
	workspace *WorkspaceData,
	err error,
	count int,
) {
	if d.closed || !d.paletteRescanPending || d.paletteRescanRequest != requestID || d.workspace == nil ||
		d.workspace.Repository.Path != repository.Path || d.generation != generation {
		return
	}
	defer func() { d.rescanSettingsSeq = nil }()
	d.paletteRescanPending = false
	d.paletteRescanCancel = nil
	invalidating := d.cacheInvalidating
	d.cacheInvalidating = false
	d.settingsSnapshot.BusyOperation = ""
	if err != nil || workspace == nil {
		if err == nil {
			err = fmt.Errorf("workspace reload returned no data")
		}
		if invalidating {
			d.restoreWorkspacePreview()
		}
		d.reportRescanFailureOnUI(invalidating, err)
		d.bumpPaletteContextOnUI()
	} else {
		d.paletteRescanError = ""
		preserveSettingsChangedDuringRescan(
			workspace, d.workspace, d.rescanSettingsSeq, d.settingsWorkspaceSequence,
		)
		if invalidating {
			workspace.Viewport = d.workspace.Viewport
			workspace.ViewportSaved = d.workspace.ViewportSaved
		}
		d.cancelPaletteAssetSearchOnUI(true)
		if d.preview != nil {
			if invalidating {
				d.deferUIEffect(d.preview.setRepository(repository.Path))
			}
			d.preview.enableScannedPNG(repository.Path)
		}
		cancel := d.finishNavigationResultOnUI(&desktopNavigationResult{
			transition: navigationTransition{kind: navigationReplace},
			generation: generation,
			payload:    desktopNavigationPayload{workspace: workspace},
		})
		if cancel != nil {
			d.deferUIEffect(cancel)
		}
		if folder := d.assetFolder; folder != nil {
			if invalidating {
				refreshInvalidatedFolderSources(folder, workspace)
			} else {
				d.loadAssetFolderOnUI(folder.path)
			}
		}
		if invalidating {
			d.settingsSnapshot.Feedback = fmt.Sprintf("Generated preview files removed: %d.", count)
		} else {
			d.recordPaletteRecentOnUI(actionID)
			d.settingsSnapshot.Feedback = "Repository rescanned."
		}
		d.bumpPaletteContextOnUI()
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) reportRescanFailureOnUI(invalidating bool, err error) {
	if isOnlyContextCancellation(err) {
		return
	}
	reason := "The current workspace remains open. Try again."
	if errors.Is(err, errRepositoryRescanQueueUnavailable) {
		reason = "The repository queue is unavailable. Try again."
	}
	if invalidating {
		log.Printf("loom: invalidate preview cache: %v", err)
		d.showWorkspaceActionFailureOnUI("Couldn’t invalidate the preview cache", reason)
		return
	}
	log.Printf("native repository failure operation=rescan category=%s cause=%v", classifyPreviewError(err), err)
	d.paletteRescanError = reason
	d.showWorkspaceActionFailureOnUI("Repository rescan failed", reason)
}

// Retain the folder and its order without starting a new discovery pass.
func refreshInvalidatedFolderSources(folder *assetFolderView, workspace *WorkspaceData) {
	registered := make(map[int64]service.LibraryRow, len(workspace.Assets)+len(workspace.ArchivedAssets))
	for _, rows := range [][]service.LibraryRow{workspace.Assets, workspace.ArchivedAssets} {
		for _, row := range rows {
			registered[row.ID] = row
		}
	}
	for i, row := range folder.rows {
		if current, ok := registered[row.ID]; ok {
			folder.rows[i].SourceRevision = current.SourceRevision
			folder.rows[i].SourceFingerprint = current.SourceFingerprint
		}
	}
}

func (d *Desktop) cancelPaletteRescanOnUI() {
	d.rescanSettingsSeq = nil
	if d.paletteRescanCancel != nil {
		d.paletteRescanCancel()
		d.paletteRescanCancel = nil
		d.paletteRescanRequest++
	}
	if d.paletteRescanCommandID != 0 && d.owner != nil && d.owner.Cancel(d.paletteRescanCommandID) {
		d.owner.AcknowledgeRescanOutcome(d.paletteRescanCommandID)
		d.paletteRescanCommandID = 0
	}
	if d.cacheInvalidating {
		d.cacheInvalidating = false
		d.restoreWorkspacePreview()
	}
	if d.paletteRescanPending {
		d.paletteRescanPending = false
		d.settingsSnapshot.BusyOperation = ""
		d.bumpPaletteContextOnUI()
	}
}

func copySettingSequences(source map[SettingKey]uint64) map[SettingKey]uint64 {
	snapshot := make(map[SettingKey]uint64, len(source))
	for key, sequence := range source {
		snapshot[key] = sequence
	}
	return snapshot
}

func preserveSettingsChangedDuringRescan(
	replacement *WorkspaceData,
	current *WorkspaceData,
	started map[SettingKey]uint64,
	settled map[SettingKey]uint64,
) {
	if replacement == nil || current == nil || replacement.Repository.Path != current.Repository.Path {
		return
	}
	// A same-mode rescan refreshes repository data, not the mounted projection.
	// If mode changed while the rescan waited in the serialized command queue,
	// use the replacement's authoritative projection instead.
	if normalizeCanvasMode(replacement.Mode) == normalizeCanvasMode(current.Mode) {
		replacement.CanvasLayoutWidth = current.CanvasLayoutWidth
		replacement.SampledCanvasLayoutWidth = current.SampledCanvasLayoutWidth
		replacement.GroupSpacing = current.GroupSpacing
	} else {
		replacement.SampledCanvasLayoutWidth = 0
	}
	// Keep values whose Settings save settled after the replacement snapshot began loading.
	if settled[SettingViewLayoutWidth] > started[SettingViewLayoutWidth] {
		replacement.LayoutWidthSetting = current.LayoutWidthSetting
	}
	if settled[SettingGroupSpacing] > started[SettingGroupSpacing] {
		replacement.ConfiguredGroupSpacing = current.ConfiguredGroupSpacing
	}
}
