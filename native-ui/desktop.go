package nativeui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type desktopLoad func(context.Context) (*WorkspaceData, []repoapp.Repository, error)

var errRepositoryNavigationQueueUnavailable = errors.New("repository navigation queue is unavailable")

type uiDispatcher interface {
	Invalidate()
	Dispatch(func())
}

type windowDispatcher struct{ window *mygo.Window }

func (d windowDispatcher) Invalidate()            { d.window.Invalidate() }
func (d windowDispatcher) Dispatch(update func()) { d.window.Update(update) }

type Desktop struct {
	repositories        *repoapp.Application
	dispatcher          uiDispatcher
	owner               *repositoryCommandOwner
	recent              []repoapp.Repository
	recentWarning       string
	workspace           *WorkspaceData
	page                workspacePage
	pairingFilter       assetPairingFilter
	selectedID          int64
	assetSort           assetSortOrder
	assetOrder          []int
	undatedAssetCount   bool
	errorText           string
	loading             bool
	closed              bool
	palette             CommandPaletteState
	pageFocus           ui.Handle
	commandButtonFocus  ui.Handle
	paletteFromHeader   bool
	focusLanding        bool
	generation          uint64
	cancel              context.CancelFunc
	activeID            uint64
	activeSafeErrorFlag bool
	commandState        map[uint64]desktopCommandState
	shutdownDone        <-chan struct{}
	preview             *desktopPreview
	previewBitmap       *ui.Bitmap
	previewPixels       *image.RGBA
	previewStatus       previewViewState
	stateMu             sync.Mutex
	operationMu         sync.Mutex
	noticeMu            sync.Mutex
	noticeQueued        bool
	pendingNotice       func()
}

type desktopCommandState struct {
	generation uint64
	workspace  *WorkspaceData
	recent     []repoapp.Repository
	err        error
	safeError  bool
}

func NewDesktop(picker repoapp.DirectoryPicker) *Desktop {
	desktop := &Desktop{
		repositories: repoapp.New(picker),
	}
	recent, err := desktop.repositories.ListRecent()
	desktop.recent = recent
	desktop.setRecentWarning(err)
	return desktop
}

// AttachWindow enables background database and native-dialog work to publish
// state on MyGo's UI thread. Tests leave it nil for synchronous UI actions.
func (d *Desktop) AttachWindow(window *mygo.Window) {
	d.attachDispatcher(windowDispatcher{window: window})
	window.OnClosed(d.Close)
}

func (d *Desktop) attachDispatcher(dispatcher uiDispatcher) {
	if d.owner != nil {
		return
	}
	d.dispatcher = dispatcher
	d.commandState = make(map[uint64]desktopCommandState)
	d.preview = newDesktopPreview(d)
	d.owner = newRepositoryCommandOwner(d.executeRepositoryCommand, d.dispatchCommandNotice, d.applyCommandOutcome)
}

func (d *Desktop) View(c *ui.Context) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyK, func() {
		if !d.palette.Open {
			d.paletteFromHeader = false
		}
		d.openCommandPalette()
	})
	errorText := d.displayErrorText()
	if d.workspace == nil {
		actions := LandingActions{
			OpenFolder: d.openFolder,
			CreateRepo: d.createRepo,
			SelectRepo: d.openRepository,
		}
		ui.Box(c).Fill().Focusable().Label("Recent repositories").Bind(&d.pageFocus).Children(func() {
			landingState(d.recent, actions, errorText, d.loading)(c)
		})
		if d.focusLanding {
			d.pageFocus.Focus(c)
			d.focusLanding = false
		}
		d.renderCommandPalette(c)
		return
	}
	d.ensurePreviewBitmap()
	var selectRepository func(string)
	var openRecentRepositories func()
	var openCommandPalette func()
	if !d.closed && !d.loading && d.owner != nil && d.dispatcher != nil {
		selectRepository = d.switchRecentRepository
		openCommandPalette = func() {
			d.paletteFromHeader = true
			d.openCommandPalette()
		}
		openRecentRepositories = func() {
			if !d.closed && !d.loading {
				d.backToRecent()
			}
		}
	}
	setPairingFilter := d.pairingFilterAction()
	ui.Box(c).Fill().Focusable().Label("Workspace page").Bind(&d.pageFocus).Children(func() {
		workspaceView(c, d.workspace, d.page, d.selectedID, errorText, d.loading, workspaceActions{
			Back:                   d.backToRecent,
			OpenCommandPalette:     openCommandPalette,
			CommandPaletteFocus:    &d.commandButtonFocus,
			SetPage:                d.changePage,
			SelectAsset:            d.selectAsset,
			PairingFilter:          d.pairingFilter,
			SetPairingFilter:       setPairingFilter,
			ChangeCamera:           d.changeCamera,
			Repositories:           d.recent,
			SelectRepository:       selectRepository,
			OpenRecentRepositories: openRecentRepositories,
			AssetSort:              d.assetSort,
			AssetOrder:             d.assetOrder,
			UndatedAssetCount:      d.undatedAssetCount,
			SetAssetSort:           d.assetSortAction(),
		}, previewPane{Bitmap: d.previewBitmap, Status: d.previewStatus})
	})
	d.renderCommandPalette(c)
}

func (d *Desktop) openCommandPalette() {
	if d.closed || d.loading || d.workspace == nil || d.palette.Open {
		return
	}
	d.palette.Open = true
	d.palette.Query = ""
	d.palette.AssetRepositoryID = ""
	d.palette.AssetRequestID = ""
}

func (d *Desktop) renderCommandPalette(c *ui.Context) {
	if !d.palette.Open {
		return
	}
	ready := !d.closed && !d.loading && d.workspace != nil
	actions := []CommandAction{
		{ID: "open-assets", Label: "Open Assets", Description: "Show repository assets", Category: "Workspace", Enabled: ready},
		{ID: "open-canvas", Label: "Open Canvas", Description: "Show placed assets", Category: "Workspace", Enabled: ready},
		{ID: "recent-repositories", Label: "Recent repositories", Description: "Return to recent repositories", Category: "Workspace", Enabled: ready},
	}
	CommandPalette(c, &d.palette, CommandPaletteData{
		OwnerGeneration:         d.generation,
		OwnerGenerationRequired: true,
		Actions:                 actions,
		AssetSearchUnavailable:  true,
	}, CommandPaletteActions{
		CurrentOwnerGeneration: func() uint64 { return d.generation },
		Dismiss: func() {
			if d.paletteFromHeader {
				d.commandButtonFocus.Focus(c)
				d.paletteFromHeader = false
			}
		},
		Run: func(action CommandAction) {
			if d.closed || d.loading || d.workspace == nil {
				return
			}
			switch action.ID {
			case "open-assets":
				d.changePage(assetsPage)
				d.pageFocus.Focus(c)
			case "open-canvas":
				d.changePage(canvasPage)
				d.pageFocus.Focus(c)
			case "recent-repositories":
				d.focusLanding = true
				d.backToRecent()
			}
		},
	})
}

func (d *Desktop) resetCommandPalette() {
	d.palette = CommandPaletteState{}
	d.paletteFromHeader = false
}

func (d *Desktop) switchRecentRepository(path string) {
	if d.closed || d.loading || d.owner == nil || d.dispatcher == nil || d.workspace == nil || path == "" || path == d.workspace.Repository.Path {
		return
	}
	d.openRepositoryForSwitch(path)
}

func (d *Desktop) changePage(page workspacePage) {
	d.page = page
	if page == assetsPage && d.selectedID > 0 {
		if !d.selectedAssetMatchesPairingFilter() {
			d.selectAsset(0)
		} else {
			d.previewStatus = previewViewState{Kind: previewViewLoading}
		}
	}
	if d.preview != nil {
		d.preview.setSelection(d.selectedID, d.selectedAssetIsVideo(), page == assetsPage)
	}
}

func (d *Desktop) selectedAssetMatchesPairingFilter() bool {
	if d.workspace == nil || d.selectedID <= 0 {
		return false
	}
	for i := range d.workspace.Assets {
		asset := d.workspace.Assets[i]
		if asset.ID == d.selectedID {
			return d.pairingFilter.matches(asset)
		}
	}
	return false
}

func (d *Desktop) selectAsset(id int64) {
	if d.selectedID == id {
		return
	}
	d.selectedID = id
	kind := previewViewLoading
	if id == 0 {
		kind = previewViewIdle
	}
	d.previewStatus = previewViewState{Kind: kind}
	d.clearPreviewBitmap()
	if d.preview != nil {
		d.preview.setSelection(id, d.selectedAssetIsVideo(), d.page == assetsPage)
	}
}

func (d *Desktop) pairingFilterAction() func(assetPairingFilter) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(filter assetPairingFilter) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || !filter.valid() {
			return
		}
		d.pairingFilter = filter
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if filter.matches(asset) {
					return
				}
				d.selectAsset(0)
				return
			}
		}
		d.selectAsset(0)
	}
}

func (d *Desktop) assetSortAction() func(assetSortOrder) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(order assetSortOrder) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || !order.valid() || order == d.assetSort {
			return
		}
		d.assetSort = order
		d.rebuildAssetOrder()
	}
}

func (d *Desktop) rebuildAssetOrder() {
	if d.workspace == nil {
		d.assetOrder = nil
		d.undatedAssetCount = false
		return
	}
	d.assetOrder, d.undatedAssetCount = indexAssetsByCreatedAt(d.workspace.Assets, d.assetSort)
}

func (d *Desktop) openRepository(path string) {
	d.openRepositoryWithErrorPolicy(path, false)
}

func (d *Desktop) openRepositoryForSwitch(path string) {
	d.openRepositoryWithErrorPolicy(path, true)
}

func (d *Desktop) openRepositoryWithErrorPolicy(path string, safeError bool) {
	d.startLoadWithSafeError(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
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
	}, safeError)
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
	if d.workspace == nil {
		return
	}
	d.workspace.Viewport = viewport
}

func (d *Desktop) backToRecent() {
	d.invalidateOperation()
	d.assetSort = assetsNewestFirst
	if d.preview != nil {
		d.preview.setRepository("")
	}
	d.previewStatus = previewViewState{Kind: previewViewIdle}
	d.clearPreviewBitmap()
	d.workspace = nil
	d.rebuildAssetOrder()
	d.selectedID = 0
	d.pairingFilter = pairingAll
	d.page = assetsPage
	d.errorText = ""
	d.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		recent, err := d.repositories.ListRecent()
		return nil, recent, err
	})
}

func (d *Desktop) startLoad(load desktopLoad) {
	d.startLoadWithSafeError(load, false)
}

func (d *Desktop) startLoadWithSafeError(load desktopLoad, safeError bool) {
	d.resetCommandPalette()
	if d.preview != nil {
		d.preview.setRepository("")
	}
	d.previewStatus = previewViewState{Kind: previewViewIdle}
	d.clearPreviewBitmap()
	ctx, generation, previousID := d.beginOperation()
	d.stateMu.Lock()
	d.activeSafeErrorFlag = safeError
	d.stateMu.Unlock()
	if d.owner != nil && previousID != 0 {
		d.owner.Cancel(previousID)
	}
	d.loading = true
	d.errorText = ""
	if d.owner != nil {
		if d.dispatcher != nil {
			d.dispatcher.Invalidate()
		}
		id, accepted := d.owner.Accept(repositoryCommand{
			kind:       navigateCommand,
			generation: generation,
			ctx:        ctx,
			load:       load,
			safeError:  safeError,
		})
		if !accepted {
			d.endOperation(generation)
			d.loading = false
			d.restoreWorkspacePreview()
			queueErr := errRepositoryNavigationQueueUnavailable
			if safeError {
				d.setRepositorySwitchError(queueErr)
			} else {
				d.setError(queueErr)
			}
			return
		}
		d.stateMu.Lock()
		if !d.closed && d.generation == generation {
			d.activeID = id
		}
		d.stateMu.Unlock()
		return
	}
	if d.dispatcher == nil {
		workspace, recent, err := d.runOperation(ctx, load)
		d.finishLoadWithSafeError(generation, workspace, recent, err, safeError)
		return
	}
	d.dispatcher.Invalidate()
	go func() {
		workspace, recent, err := d.runOperation(ctx, load)
		d.dispatch(generation, func() { d.finishLoadWithSafeError(generation, workspace, recent, err, safeError) })
	}()
}

func (d *Desktop) runOperation(ctx context.Context, load desktopLoad) (*WorkspaceData, []repoapp.Repository, error) {
	d.operationMu.Lock()
	defer d.operationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return load(ctx)
}

func (d *Desktop) finishLoad(generation uint64, workspace *WorkspaceData, recent []repoapp.Repository, err error) {
	d.finishLoadWithSafeError(generation, workspace, recent, err, false)
}

func (d *Desktop) finishLoadWithSafeError(generation uint64, workspace *WorkspaceData, recent []repoapp.Repository, err error, safeError bool) {
	if !d.isCurrent(generation) {
		return
	}
	d.endOperation(generation)
	d.loading = false
	if workspace != nil {
		repositoryChanged := d.workspace == nil || d.workspace.Repository.Path != workspace.Repository.Path
		if repositoryChanged {
			d.selectedID = 0
			d.pairingFilter = pairingAll
			d.page = assetsPage
			d.assetSort = assetsNewestFirst
			d.previewStatus = previewViewState{Kind: previewViewIdle}
			d.clearPreviewBitmap()
		}
		d.workspace = workspace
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
		err = nil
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

func (d *Desktop) beginOperation() (context.Context, uint64, uint64) {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	previousID := d.activeID
	d.activeID = 0
	clear(d.commandState)
	if d.cancel != nil {
		d.cancel()
	}
	d.generation++
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	return ctx, d.generation, previousID
}

func (d *Desktop) invalidateOperation() {
	d.stateMu.Lock()
	previousID := d.activeID
	d.activeID = 0
	clear(d.commandState)
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.generation++
	d.stateMu.Unlock()
	if d.owner != nil && previousID != 0 {
		d.owner.Cancel(previousID)
	}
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
	d.pairingFilter = pairingAll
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
	for _, operation := range owner.shutdownFailures() {
		if operation.Err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("accepted repository command %d ended with status %s during shutdown: %w", operation.ID, operation.Status, operation.Err))
		} else {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("accepted repository command %d ended with status %s during shutdown", operation.ID, operation.Status))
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

func (d *Desktop) setError(err error) {
	if err == nil {
		d.errorText = ""
		return
	}
	d.errorText = "Workspace error: " + err.Error()
}

func (d *Desktop) setRecentWarning(err error) {
	if err == nil {
		d.recentWarning = ""
		return
	}
	d.recentWarning = "Recent repositories warning: " + err.Error()
}

func (d *Desktop) displayErrorText() string {
	if d.errorText == "" {
		return d.recentWarning
	}
	if d.recentWarning == "" {
		return d.errorText
	}
	return d.errorText + "\n" + d.recentWarning
}
