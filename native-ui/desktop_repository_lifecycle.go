package nativeui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"loom/internal/repoapp"
	"loom/internal/service"
)

var errRepositoryNavigationQueueUnavailable = errors.New("repository navigation queue is unavailable")

type desktopLoad func(context.Context) (*WorkspaceData, []repoapp.Repository, error)

func (d *Desktop) openRepository(path string) {
	d.openRepositoryWithTransition(path, navigationReplace)
}

func (d *Desktop) openRepositoryForSwitch(path string) {
	d.openRepositoryWithTransition(path, navigationSwitch)
}

func (d *Desktop) openRepositoryWithTransition(path string, kind navigationKind) {
	transition := navigationTransition{kind: kind}
	d.startNavigation(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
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
	d.startLoad(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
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
	d.startLoad(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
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
				d.owner.Cancel(previousCameraID)
			}
			d.cameraStatus = "Camera not saved: save queue is unavailable."
			log.Printf("native camera failure operation=viewport_save category=queue_unavailable")
			return
		}
		d.cameraCommandID = id
		d.cameraCommandPath = repositoryPath
		if d.dispatcher != nil {
			d.dispatcher.Invalidate()
		}
		return
	}
	d.operationMu.Lock()
	err := (&service.ImageService{}).SetViewport(repositoryPath, snapshot)
	d.operationMu.Unlock()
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
	d.startNavigation(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		recent, err := d.repositories.ListRecent()
		return nil, recent, err
	}, navigationTransition{kind: navigationBackToRecent})
}

func (d *Desktop) startLoad(load desktopLoad) {
	d.startNavigation(load, navigationTransition{kind: navigationReplace})
}

func (d *Desktop) startNavigation(load desktopLoad, transition navigationTransition) {
	if d.owner != nil && d.workspace != nil {
		if strings.HasPrefix(d.cameraStatus, "Camera not saved:") {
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
		workspace, recent, err := d.runOperation(ctx, load)
		d.finishNavigation(&desktopNavigationResult{
			transition: transition, generation: generation,
			payload: desktopNavigationPayload{workspace: workspace, recent: recent, err: err},
		})
		return
	}
	d.dispatcher.Invalidate()
	go func() {
		workspace, recent, err := d.runOperation(ctx, load)
		d.dispatch(generation, func() {
			d.finishNavigation(&desktopNavigationResult{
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
	if d.cameraCommandID != 0 && d.cameraStatus == "Saving camera…" {
		dependsOn = d.cameraCommandID
	}
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: navigateCommand, generation: generation, session: fmt.Sprintf("native-navigation#%d", generation),
		ctx: ctx, load: load,
		navigation: transition, dependsOn: dependsOn,
	})
	if !accepted {
		cancel()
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
		cancel()
		d.owner.Cancel(id)
		return
	}
	d.generation = generation
	d.activeID = id
	d.cancel = cancel
	d.stateMu.Unlock()
	if previousCancel != nil {
		previousCancel()
	}
	if previousID != 0 {
		d.owner.Cancel(previousID)
	}
	d.filterNotice = ""
	d.resetCommandPalette()
	d.loading = true
	d.errorText = ""
	if d.dispatcher != nil {
		d.dispatcher.Invalidate()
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
	if result == nil || !d.isCurrent(result.generation) {
		return
	}
	d.finishNavigationResult(result)
}

func (d *Desktop) finishNavigationResult(result *desktopNavigationResult) {
	generation := result.generation
	workspace, recent, err := result.payload.workspace, result.payload.recent, result.payload.err
	safeError := result.transition.kind == navigationSwitch
	if !d.isCurrent(generation) {
		return
	}
	d.endOperation(generation)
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
			d.preview.setRepository(workspace.Repository.Path)
			d.preview.setSelection(d.selectedID, d.selectedAssetIsVideo(), d.page == assetsPage)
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
		return
	}
	d.errorText = ""
}

func (d *Desktop) clearWorkspaceForRecent() {
	d.filterNotice = ""
	d.assetSort = assetsNewestFirst
	if d.preview != nil {
		d.preview.setRepository("")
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
	d.preview.setRepository(d.workspace.Repository.Path)
	d.preview.setSelection(d.selectedID, d.selectedAssetIsVideo(), d.page == assetsPage)
}

func (d *Desktop) beginOperation() (context.Context, uint64) {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	d.activeID = 0
	if d.cancel != nil {
		d.cancel()
	}
	d.generation++
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	return ctx, d.generation
}

func (d *Desktop) endOperation(generation uint64) {
	d.stateMu.Lock()
	if d.generation == generation {
		d.activeID = 0
		if d.cancel != nil {
			d.cancel()
			d.cancel = nil
		}
	}
	d.stateMu.Unlock()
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
		if d.isCurrent(generation) {
			update()
		}
	})
}

// Close invalidates pending callbacks and cancels work when the native window
// closes. Services that do not accept contexts may finish, but cannot publish.
func (d *Desktop) Close() {
	d.stateMu.Lock()
	if d.closed {
		d.stateMu.Unlock()
		return
	}
	d.closed = true
	d.filterNotice = ""
	d.pairingFilter = pairingAll
	d.availabilityFilter = availabilityAllActive
	d.tagFilterKey = 0
	d.tagFilterCatalog = assetTagFilterCatalog{}
	d.assetSort = assetsNewestFirst
	d.assetOrder = nil
	d.undatedAssetCount = false
	d.resetCommandPalette()
	d.generation++
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	activeID := d.activeID
	d.activeID = 0
	if d.owner != nil {
		d.shutdownDone = d.owner.Shutdown("native-window", activeID)
	}
	if d.preview != nil {
		d.preview.close()
	}
	d.stateMu.Unlock()
}

// WaitForShutdown waits for accepted repository operations and the close
// barrier to reach terminal outcomes. It returns failures from active work
// that could not be published after close. Call it after the app event loop.
func (d *Desktop) WaitForShutdown(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("native desktop shutdown wait requires a context")
	}
	d.stateMu.Lock()
	owner, done := d.owner, d.shutdownDone
	d.stateMu.Unlock()
	var shutdownErrors []error
	if owner != nil {
		if done == nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native desktop shutdown was not requested"))
		} else {
			select {
			case <-done:
			case <-ctx.Done():
				shutdownErrors = append(shutdownErrors, fmt.Errorf("accepted native repository work may still be running: %w", ctx.Err()))
			}
		}
	}
	if d.preview != nil {
		if err := d.preview.wait(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native preview shutdown failed: %w", err))
		}
	}
	if owner == nil || done == nil {
		return errors.Join(shutdownErrors...)
	}
	outcome, ok := owner.shutdownOutcome()
	if !ok {
		select {
		case <-done:
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native command owner drained without a shutdown outcome"))
		default:
		}
		return errors.Join(shutdownErrors...)
	}
	if outcome.Status != commandSucceeded {
		if outcome.Err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native shutdown barrier ended with status %s: %w", outcome.Status, outcome.Err))
		} else {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("native shutdown barrier ended with status %s", outcome.Status))
		}
	}
	if count, operation := owner.shutdownFailureSummary(); count > 0 {
		if operation.Err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("%d accepted repository command(s) failed during shutdown; representative command %d ended with status %s: %w", count, operation.ID, operation.Status, operation.Err))
		} else {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("%d accepted repository command(s) failed during shutdown; representative command %d ended with status %s", count, operation.ID, operation.Status))
		}
	}
	return errors.Join(shutdownErrors...)
}

// RunApp runs the native event loop, then waits until all accepted repository
// work reaches a terminal outcome. It deliberately has no shutdown deadline:
// returning early could interrupt a filesystem/database mutation. The wait
// starts only after the UI loop returns, so it does not block UI dispatch.
func (d *Desktop) RunApp(run func() error) error {
	if run == nil {
		return fmt.Errorf("native desktop app runner is required")
	}
	return d.runApp(run, 0, nil)
}

func (d *Desktop) runApp(run func() error, waitLimit time.Duration, onWaitLimit func()) (err error) {
	defer func() {
		panicValue := recover()
		d.Close()
		ctx := context.Background()
		cancel := func() {}
		if waitLimit > 0 {
			ctx, cancel = context.WithTimeout(ctx, waitLimit)
		}
		shutdownErr := d.WaitForShutdown(ctx)
		cancel()
		if errors.Is(shutdownErr, context.DeadlineExceeded) {
			if onWaitLimit != nil {
				onWaitLimit()
			}
			// A test deadline, or a future bounded status wait, is not permission
			// to exit while accepted work can still be mutating repository state.
			shutdownErr = d.WaitForShutdown(context.Background())
		}
		if panicValue != nil {
			if shutdownErr != nil {
				// The return value is lost while a panic is unwinding. Preserve the
				// diagnostic on stderr before re-panicking with the original value.
				log.Printf("native desktop shutdown failed while unwinding application panic: %v", shutdownErr)
			}
			panic(panicValue)
		}
		err = errors.Join(err, shutdownErr)
	}()
	return run()
}
