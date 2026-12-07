package nativeui

import (
	"context"
	"fmt"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type paletteRescanOperation func(context.Context, string) (int, error)

func (d *Desktop) startPaletteRescanOnUI(actionID string) {
	if d.closed || d.loading || d.workspace == nil || d.dispatcher == nil || d.paletteRescanPending {
		return
	}
	path, generation := d.workspace.Repository.Path, d.generation
	repository := d.workspace.Repository
	d.paletteRescanRequest++
	requestID := d.paletteRescanRequest
	ctx, cancel := context.WithCancel(context.Background())
	d.paletteRescanCancel = cancel
	d.paletteRescanPending = true
	d.paletteRescanError = ""
	d.errorText = ""
	d.settingsSnapshot.Feedback = ""
	d.bumpPaletteContextOnUI()
	d.settingsSnapshot.BusyOperation = "rescan"
	dispatcher := d.dispatcher
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		cancel()
		d.paletteRescanPending = false
		d.paletteRescanCancel = nil
		d.paletteRescanError = "The window is shutting down."
		return
	}
	rescan := d.paletteRescan
	if rescan == nil {
		rescan = (&service.ImageService{}).RescanRepositoryContext
	}
	go func() {
		defer workDone()
		_, err := rescan(ctx, path)
		var workspace *WorkspaceData
		if err == nil && ctx.Err() == nil {
			workspace, err = LoadWorkspaceContext(ctx, repository)
		}
		if ctx.Err() != nil {
			return
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				d.finishPaletteRescanOnUI(requestID, actionID, repository, generation, workspace, err)
			})
		})
	}()
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) finishPaletteRescanOnUI(
	requestID uint64,
	actionID string,
	repository repoapp.Repository,
	generation uint64,
	workspace *WorkspaceData,
	err error,
) {
	if d.closed || !d.paletteRescanPending || d.paletteRescanRequest != requestID || d.workspace == nil ||
		d.workspace.Repository.Path != repository.Path || d.generation != generation {
		return
	}
	d.paletteRescanPending = false
	d.paletteRescanCancel = nil
	d.settingsSnapshot.BusyOperation = ""
	if err != nil || workspace == nil {
		if err == nil {
			err = fmt.Errorf("workspace reload returned no data")
		}
		d.paletteRescanError = err.Error()
		d.errorText = "Repository rescan failed: " + err.Error()
		d.settingsSnapshot.Feedback = d.errorText
		d.bumpPaletteContextOnUI()
	} else {
		d.paletteRescanError = ""
		d.cancelPaletteAssetSearchOnUI(true)
		cancel := d.finishNavigationResultOnUI(&desktopNavigationResult{
			transition: navigationTransition{kind: navigationReplace},
			generation: generation,
			payload:    desktopNavigationPayload{workspace: workspace},
		})
		if cancel != nil {
			d.deferUIEffect(cancel)
		}
		d.recordPaletteRecentOnUI(actionID)
		d.settingsSnapshot.Feedback = "Repository rescanned."
		d.bumpPaletteContextOnUI()
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) cancelPaletteRescanOnUI() {
	if d.paletteRescanCancel != nil {
		d.paletteRescanCancel()
		d.paletteRescanCancel = nil
		d.paletteRescanRequest++
	}
	if d.paletteRescanPending {
		d.paletteRescanPending = false
		d.settingsSnapshot.BusyOperation = ""
		d.bumpPaletteContextOnUI()
	}
}
