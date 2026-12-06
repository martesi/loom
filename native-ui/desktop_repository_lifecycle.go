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

func (d *Desktop) openRepository(path string) {
	d.runOnUI(func() { d.openRepositoryOnUI(path) })
}

func (d *Desktop) openRepositoryOnUI(path string) {
	d.openRepositoryWithTransitionOnUI(path, navigationReplace)
}

func (d *Desktop) openRepositoryForSwitch(path string) {
	d.runOnUI(func() { d.openRepositoryForSwitchOnUI(path) })
}

func (d *Desktop) openRepositoryForSwitchOnUI(path string) {
	d.openRepositoryWithTransitionOnUI(path, navigationSwitch)
}

func (d *Desktop) openRepositoryWithTransition(path string, kind navigationKind) {
	d.runOnUI(func() { d.openRepositoryWithTransitionOnUI(path, kind) })
}

func (d *Desktop) openRepositoryWithTransitionOnUI(path string, kind navigationKind) {
	transition := navigationTransition{kind: kind}
	d.startNavigationOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		repository, err := d.repositories.Open(path)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		return workspace, recent, err
	}, transition)
}

func (d *Desktop) openFolder() {
	d.runOnUI(d.openFolderOnUI)
}

func (d *Desktop) openFolderOnUI() {
	d.startLoadOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		repository, err := d.repositories.OpenFolderContext(ctx)
		if err != nil || repository == nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		return workspace, recent, err
	})
}

func (d *Desktop) createRepo() {
	d.runOnUI(d.createRepoOnUI)
}

func (d *Desktop) createRepoOnUI() {
	d.startLoadOnUI(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		repository, err := d.repositories.CreateRepoContext(ctx)
		if err != nil || repository == nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		return workspace, recent, err
	})
}

func (d *Desktop) changeCamera(viewport service.Viewport) {
	d.runOnUI(func() { d.changeCameraOnUI(viewport) })
}

func (d *Desktop) changeCameraOnUI(viewport service.Viewport) {
	if d.workspace == nil || d.loading || d.closed {
		return
	}
	repositoryPath := d.workspace.Repository.Path
	snapshot := viewport
	d.workspace.Viewport = viewport
	d.cameraStatus = "Saving camera…"
	if d.owner != nil {
		// A newer user input becomes the displayed intent even if the owner
		// cannot accept it. A previous completion must not mark it saved.
		previousCameraID := d.cameraCommandID
		d.cameraCommandID = 0
		d.cameraCommandPath = repositoryPath
		d.stateMu.Lock()
		generation := d.generation
		d.stateMu.Unlock()
		session := fmt.Sprintf("%s#%d", repositoryPath, generation)
		id, accepted := d.owner.Accept(repositoryCommand{
			kind: setCameraCommand, session: session, targetPath: repositoryPath, camera: snapshot,
		})
		if !accepted {
			if previousCameraID != 0 {
				d.deferUIEffect(func() { d.owner.Cancel(previousCameraID) })
			}
			d.cameraStatus = "Camera not saved: save queue is unavailable."
			log.Printf("native camera failure operation=viewport_save category=queue_unavailable")
			d.deferUIEffect(d.dispatcher.Invalidate)
			return
		}
		d.cameraCommandID = id
		d.cameraCommandPath = repositoryPath
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	var err error
	d.runOutsideUI(func() {
		d.operationMu.Lock()
		defer d.operationMu.Unlock()
		err = (&service.ImageService{}).SetViewport(repositoryPath, snapshot)
	})
	if !d.isCurrent(generation) || d.workspace == nil || d.workspace.Repository.Path != repositoryPath || d.workspace.Viewport != snapshot {
		return
	}
	if err != nil {
		if validViewport(snapshot) {
			d.cameraStatus = cameraNotSavedMessage(commandOutcome{Status: commandUnknown, Err: err})
		} else {
			d.cameraStatus = "Camera not saved: invalid viewport."
		}
		log.Printf("native camera failure operation=viewport_save cause_type=%T", err)
		return
	}
	d.cameraStatus = "Camera saved."
}

func (d *Desktop) backToRecent() {
	d.runOnUI(d.backToRecentOnUI)
}

func (d *Desktop) backToRecentOnUI() {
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
	d.resetCommandPalette()
	ctx, generation := d.beginOperation()
	d.loading = true
	d.errorText = ""
	if d.dispatcher == nil {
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
	d.deferUIEffect(d.dispatcher.Invalidate)
	go func() {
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
	if d.workspace != nil && d.cameraCommandPath == d.workspace.Repository.Path &&
		d.cameraCommandID != 0 && d.cameraStatus == "Saving camera…" {
		dependsOn = d.cameraCommandID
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
		if transition.kind == navigationSwitch {
			d.setRepositorySwitchError(queueErr)
		} else {
			d.setError(queueErr)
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
	d.resetCommandPalette()
	d.loading = true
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
	safeError := result.transition.kind == navigationSwitch
	if !d.isCurrent(generation) {
		return nil
	}
	operationCancel := d.endOperation(generation)
	d.loading = false
	if workspace != nil {
		repositoryChanged := d.workspace == nil || d.workspace.Repository.Path != workspace.Repository.Path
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
			d.filterNotice = ""
			d.selectedID = 0
			d.pairingFilter = pairingAll
			d.availabilityFilter = availabilityAllActive
			d.page = assetsPage
			d.assetSort = assetsNewestFirst
			d.previewStatus = previewViewState{Kind: previewViewIdle}
			d.clearPreviewBitmap()
		}
		d.workspace = workspace
		d.cameraStatus = cameraFailure
		if cameraFailure == "" {
			d.cameraStatus = "Camera ready."
			if workspace.ViewportSaved {
				d.cameraStatus = "Camera saved."
			}
		}
		d.cameraCommandID = 0
		d.cameraCommandPath = ""
		d.tagFilterCatalog = buildAssetTagFilterCatalog(workspace.Assets)
		d.tagFilterKey = 0
		d.rebuildAssetOrder()
		if d.preview != nil {
			d.deferUIEffect(d.preview.setRepository(workspace.Repository.Path))
			d.deferUIEffect(d.preview.setSelection(d.selectedID, d.selectedAssetIsVideo(), d.page == assetsPage))
			if d.selectedID > 0 && d.page == assetsPage {
				d.previewStatus = previewViewState{Kind: previewViewLoading}
			}
		}
	}
	if recent != nil {
		d.recent = recent
		d.setRecentWarning(err)
		if result.transition.kind != navigationBackToRecent || err == nil {
			err = nil
		}
		if workspace == nil && result.transition.kind == navigationBackToRecent && err == nil {
			d.clearWorkspaceForRecent()
		}
	}
	if err != nil {
		d.restoreWorkspacePreview()
		if safeError {
			d.setRepositorySwitchError(err)
		} else {
			d.setError(err)
		}
		return operationCancel
	}
	d.errorText = ""
	return operationCancel
}

func (d *Desktop) clearWorkspaceForRecent() {
	d.filterNotice = ""
	d.assetSort = assetsNewestFirst
	if d.preview != nil {
		d.deferUIEffect(d.preview.setRepository(""))
	}
	d.previewStatus = previewViewState{Kind: previewViewIdle}
	d.clearPreviewBitmap()
	d.workspace = nil
	d.cameraCommandID = 0
	d.cameraCommandPath = ""
	d.cameraStatus = ""
	d.rebuildAssetOrder()
	d.selectedID = 0
	d.pairingFilter = pairingAll
	d.availabilityFilter = availabilityAllActive
	d.tagFilterKey = 0
	d.tagFilterCatalog = assetTagFilterCatalog{}
	d.page = assetsPage
	d.errorText = ""
}

func (d *Desktop) setRepositorySwitchError(err error) {
	category := repositorySwitchErrorCategory(err)
	log.Printf("native repository failure operation=repository_switch category=%s", category)
	d.errorText = "Workspace error: Repository switch failed (" + category + "). The current repository remains open."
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
	d.deferUIEffect(d.preview.setSelection(d.selectedID, d.selectedAssetIsVideo(), d.page == assetsPage))
}

func (d *Desktop) beginOperation() (context.Context, uint64) {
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
