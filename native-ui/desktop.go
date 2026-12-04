package nativeui

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type desktopLoad func(context.Context) (*WorkspaceData, []repoapp.Repository, error)

type uiDispatcher interface {
	Invalidate()
	Dispatch(func())
}

type windowDispatcher struct{ window *mygo.Window }

func (d windowDispatcher) Invalidate()            { d.window.Invalidate() }
func (d windowDispatcher) Dispatch(update func()) { d.window.Update(update) }

type cameraSave struct {
	repositoryPath string
	viewport       service.Viewport
	revision       uint64
	sequence       uint64
}

type placementOutcome struct {
	workspace *WorkspaceData
	committed bool
	err       error
}

type Desktop struct {
	repositories   *repoapp.Application
	images         *service.ImageService
	dispatcher     uiDispatcher
	recent         []repoapp.Repository
	workspace      *WorkspaceData
	page           workspacePage
	selectedID     int64
	errorText      string
	noticeText     string
	loading        bool
	closed         bool
	generation     uint64
	cancel         context.CancelFunc
	stateMu        sync.Mutex
	operationMu    sync.Mutex
	cameraMu       sync.Mutex
	cameraPending  map[string]cameraSave
	cameraRevision map[string]uint64
	cameraSequence uint64
	cameraRunning  bool
	setViewport    func(string, service.Viewport) error
	placeImages    func(string, []int64, float64, float64) error
	canvasBounds   canvasBounds
	canvasRef      ui.Handle
	cameraErrors   map[string]string
}

func NewDesktop(picker repoapp.DirectoryPicker) *Desktop {
	desktop := &Desktop{
		repositories:   repoapp.New(picker),
		images:         &service.ImageService{},
		cameraPending:  make(map[string]cameraSave),
		cameraRevision: make(map[string]uint64),
		cameraErrors:   make(map[string]string),
	}
	desktop.setViewport = desktop.images.SetViewport
	desktop.placeImages = desktop.images.PlaceImages
	recent, err := desktop.repositories.ListRecent()
	desktop.recent = recent
	desktop.setError(err)
	return desktop
}

// AttachWindow enables background database and native-dialog work to publish
// state on MyGo's UI thread. Tests leave it nil for synchronous UI actions.
func (d *Desktop) AttachWindow(window *mygo.Window) {
	d.dispatcher = windowDispatcher{window: window}
	window.OnClosed(d.Close)
}

func (d *Desktop) attachDispatcher(dispatcher uiDispatcher) { d.dispatcher = dispatcher }

func (d *Desktop) View(c *ui.Context) {
	errorText := d.errorText
	if d.workspace == nil {
		actions := LandingActions{
			OpenFolder: d.openFolder,
			CreateRepo: d.createRepo,
			SelectRepo: d.openRepository,
		}
		landingState(d.recent, actions, errorText, d.noticeText, d.loading)(c)
		return
	}
	if cameraError := d.cameraErrors[d.workspace.Repository.Path]; cameraError != "" {
		if errorText != "" {
			errorText += "\n"
		}
		errorText += cameraError
	}
	workspaceView(c, d.workspace, d.page, d.selectedID, errorText, d.noticeText, d.loading, workspaceActions{
		Back:         d.backToRecent,
		SetPage:      func(page workspacePage) { d.page = page },
		SelectAsset:  func(id int64) { d.selectedID = id },
		PlaceAsset:   d.placeAsset,
		CanvasBounds: d.storeCanvasBounds,
		CanvasRef:    &d.canvasRef,
		ChangeCamera: d.changeCamera,
	})
}

func (d *Desktop) openRepository(path string) {
	d.startLoad(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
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
	})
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

func (d *Desktop) placeAsset(imageID int64) {
	if d.workspace == nil {
		return
	}
	if d.canvasBounds.width <= 0 || d.canvasBounds.height <= 0 {
		d.setError(fmt.Errorf("open the Canvas tab before adding an asset so its visible bounds can be measured"))
		return
	}
	repository := d.workspace.Repository
	bounds := d.canvasBounds
	ctx, generation := d.beginOperation()
	barrier := d.cameraBarrier()
	d.loading = true
	d.errorText = ""
	d.noticeText = ""
	d.dispatcherInvalidate()
	load := func() placementOutcome {
		d.operationMu.Lock()
		defer d.operationMu.Unlock()
		d.drainCameraSavesLocked(barrier)
		if err := ctx.Err(); err != nil {
			return placementOutcome{err: err}
		}
		current, err := LoadWorkspace(repository)
		if err != nil {
			return placementOutcome{err: err}
		}
		if err := ctx.Err(); err != nil {
			return placementOutcome{err: err}
		}
		if imageIsPlaced(current, imageID) {
			return placementOutcome{workspace: current}
		}
		x, y, err := nextCanvasPosition(current.Canvas, current.Viewport, bounds.width, bounds.height)
		if err != nil {
			return placementOutcome{err: err}
		}
		if err := ctx.Err(); err != nil {
			return placementOutcome{err: err}
		}
		// Calling PlaceImages is the mutation boundary. It is an atomic SQLite
		// transaction without context cancellation. Once entered, reconcile the
		// persisted result even if navigation cancels this UI generation.
		placeErr := d.placeImages(repository.Path, []int64{imageID}, x, y)
		refreshed, refreshErr := LoadWorkspace(repository)
		committed := placeErr == nil || imageIsPlaced(refreshed, imageID)
		if refreshErr != nil {
			if placeErr != nil {
				return placementOutcome{committed: committed, err: errors.Join(placeErr, fmt.Errorf("reload canvas after placement: %w", refreshErr))}
			}
			return placementOutcome{committed: true, err: fmt.Errorf("placement committed but canvas refresh failed: %w", refreshErr)}
		}
		if imageIsPlaced(refreshed, imageID) {
			return placementOutcome{workspace: refreshed, committed: true}
		}
		if placeErr != nil {
			return placementOutcome{workspace: refreshed, err: fmt.Errorf("place image on canvas: %w", placeErr)}
		}
		return placementOutcome{workspace: refreshed, err: fmt.Errorf("placement returned without a persisted canvas position")}
	}
	if d.dispatcher == nil {
		d.finishPlacement(generation, repository, load())
		return
	}
	d.dispatcherInvalidate()
	go func() {
		outcome := load()
		if d.isCurrent(generation) {
			d.dispatch(generation, func() { d.finishPlacement(generation, repository, outcome) })
			return
		}
		if outcome.committed {
			d.dispatchCurrent(func() {
				d.noticeText = placementNotice(repository.Name, outcome.err)
			})
		}
	}()
}

func (d *Desktop) changeCamera(viewport service.Viewport) {
	if d.workspace == nil {
		return
	}
	repository := d.workspace.Repository
	d.workspace.Viewport = viewport
	d.queueCameraSave(repository.Path, viewport)
}

func (d *Desktop) backToRecent() {
	d.invalidateOperation()
	d.workspace = nil
	d.selectedID = 0
	d.page = assetsPage
	d.errorText = ""
	d.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		recent, err := d.repositories.ListRecent()
		return nil, recent, err
	})
}

func (d *Desktop) startLoad(load desktopLoad) {
	ctx, generation := d.beginOperation()
	barrier := d.cameraBarrier()
	d.loading = true
	d.errorText = ""
	d.noticeText = ""
	if d.dispatcher == nil {
		workspace, recent, err := d.runOperation(ctx, barrier, load)
		d.finishLoad(generation, workspace, recent, err)
		return
	}
	d.dispatcher.Invalidate()
	go func() {
		workspace, recent, err := d.runOperation(ctx, barrier, load)
		d.dispatch(generation, func() { d.finishLoad(generation, workspace, recent, err) })
	}()
}

func (d *Desktop) runOperation(ctx context.Context, cameraBarrier uint64, load desktopLoad) (*WorkspaceData, []repoapp.Repository, error) {
	d.operationMu.Lock()
	defer d.operationMu.Unlock()
	d.drainCameraSavesLocked(cameraBarrier)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return load(ctx)
}

func (d *Desktop) finishLoad(generation uint64, workspace *WorkspaceData, recent []repoapp.Repository, err error) {
	if !d.isCurrent(generation) {
		return
	}
	d.endOperation(generation)
	d.loading = false
	if workspace != nil {
		if d.workspace == nil || d.workspace.Repository.Path != workspace.Repository.Path {
			d.selectedID = 0
			d.page = assetsPage
		}
		d.workspace = workspace
	}
	if recent != nil {
		d.recent = recent
	}
	if err != nil {
		d.setError(err)
		return
	}
	d.errorText = ""
}

func (d *Desktop) beginOperation() (context.Context, uint64) {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
	d.generation++
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	return ctx, d.generation
}

func (d *Desktop) invalidateOperation() {
	d.stateMu.Lock()
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.generation++
	d.stateMu.Unlock()
}

func (d *Desktop) endOperation(generation uint64) {
	d.stateMu.Lock()
	if d.generation == generation && d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.stateMu.Unlock()
}

func (d *Desktop) currentGeneration() uint64 {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	return d.generation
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

func (d *Desktop) dispatchCurrent(update func()) {
	d.stateMu.Lock()
	closed, dispatcher := d.closed, d.dispatcher
	d.stateMu.Unlock()
	if closed || dispatcher == nil {
		return
	}
	dispatcher.Dispatch(func() {
		d.stateMu.Lock()
		closed := d.closed
		d.stateMu.Unlock()
		if !closed {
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
	d.generation++
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.stateMu.Unlock()
}

func (d *Desktop) queueCameraSave(repositoryPath string, viewport service.Viewport) {
	d.cameraMu.Lock()
	d.cameraSequence++
	d.cameraRevision[repositoryPath]++
	d.cameraPending[repositoryPath] = cameraSave{
		repositoryPath: repositoryPath,
		viewport:       viewport,
		revision:       d.cameraRevision[repositoryPath],
		sequence:       d.cameraSequence,
	}
	if d.cameraRunning {
		d.cameraMu.Unlock()
		return
	}
	d.cameraRunning = true
	d.cameraMu.Unlock()
	if d.dispatcher == nil {
		d.flushCameraSaves()
		return
	}
	go d.flushCameraSaves()
}

func (d *Desktop) flushCameraSaves() {
	for {
		d.operationMu.Lock()
		d.drainCameraSavesLocked(^uint64(0))
		d.operationMu.Unlock()
		d.cameraMu.Lock()
		if len(d.cameraPending) == 0 {
			d.cameraRunning = false
			d.cameraMu.Unlock()
			return
		}
		d.cameraMu.Unlock()
	}
}

// drainCameraSavesLocked must be called with operationMu held. Database reads,
// placements, and navigation can therefore drain queued camera state before
// observing a repository without discarding it.
func (d *Desktop) drainCameraSavesLocked(barrier uint64) {
	for {
		save, ok := d.takeCameraSave(barrier)
		if !ok {
			return
		}
		err := d.setViewport(save.repositoryPath, save.viewport)
		d.cameraSaveCompleted(save, err)
	}
}

func (d *Desktop) takeCameraSave(barrier uint64) (cameraSave, bool) {
	d.cameraMu.Lock()
	defer d.cameraMu.Unlock()
	var selected cameraSave
	for _, candidate := range d.cameraPending {
		if candidate.sequence <= barrier && (selected.sequence == 0 || candidate.sequence < selected.sequence) {
			selected = candidate
		}
	}
	if selected.sequence == 0 {
		return cameraSave{}, false
	}
	delete(d.cameraPending, selected.repositoryPath)
	return selected, true
}

func (d *Desktop) cameraBarrier() uint64 {
	d.cameraMu.Lock()
	defer d.cameraMu.Unlock()
	return d.cameraSequence
}

func (d *Desktop) cameraSaveCompleted(save cameraSave, err error) {
	d.cameraMu.Lock()
	current := d.cameraRevision[save.repositoryPath] == save.revision
	d.cameraMu.Unlock()
	if !current {
		return
	}
	d.dispatchCurrent(func() {
		d.cameraMu.Lock()
		current := d.cameraRevision[save.repositoryPath] == save.revision
		d.cameraMu.Unlock()
		if !current {
			return
		}
		if err != nil {
			d.cameraErrors[save.repositoryPath] = "Could not save canvas camera: " + err.Error()
			return
		}
		delete(d.cameraErrors, save.repositoryPath)
	})
}

func (d *Desktop) dispatcherInvalidate() {
	if d.dispatcher != nil {
		d.dispatcher.Invalidate()
	}
}

func (d *Desktop) storeCanvasBounds(width, height float32) {
	d.canvasBounds = canvasBounds{width: width, height: height}
}

func (d *Desktop) finishPlacement(generation uint64, repository repoapp.Repository, outcome placementOutcome) {
	if !d.isCurrent(generation) {
		return
	}
	d.endOperation(generation)
	d.loading = false
	if outcome.workspace != nil {
		d.workspace = outcome.workspace
	}
	if outcome.err != nil {
		if outcome.committed {
			d.setError(fmt.Errorf("placement committed but could not be fully reconciled: %w", outcome.err))
		} else {
			d.setError(fmt.Errorf("place asset: %w", outcome.err))
		}
		return
	}
	d.errorText = ""
	if !outcome.committed {
		d.noticeText = "The asset was already on the canvas. The workspace was refreshed from the saved repository data."
	}
	_ = repository
}

func placementNotice(repoName string, err error) string {
	if err != nil {
		return fmt.Sprintf("Placement in %q committed, but refresh failed: %v. Reopen the repository to reload it.", repoName, err)
	}
	return fmt.Sprintf("Placement in %q committed before navigation. Reopen it to view the saved canvas.", repoName)
}

func imageIsPlaced(workspace *WorkspaceData, imageID int64) bool {
	if workspace == nil || workspace.Canvas == nil {
		return false
	}
	for _, image := range workspace.Canvas.Images {
		if image.ID == imageID {
			return image.Placed
		}
	}
	return false
}

func (d *Desktop) setError(err error) {
	if err == nil {
		d.errorText = ""
		return
	}
	d.errorText = "Workspace error: " + err.Error()
}
