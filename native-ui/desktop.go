package nativeui

import (
	"context"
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
	generation     uint64
}

type Desktop struct {
	repositories  *repoapp.Application
	images        *service.ImageService
	dispatcher    uiDispatcher
	recent        []repoapp.Repository
	workspace     *WorkspaceData
	page          workspacePage
	selectedID    int64
	errorText     string
	loading       bool
	closed        bool
	generation    uint64
	cancel        context.CancelFunc
	stateMu       sync.Mutex
	operationMu   sync.Mutex
	cameraMu      sync.Mutex
	cameraPending *cameraSave
	cameraRunning bool
	setViewport   func(string, service.Viewport) error
}

func NewDesktop(picker repoapp.DirectoryPicker) *Desktop {
	desktop := &Desktop{
		repositories: repoapp.New(picker),
		images:       &service.ImageService{},
	}
	desktop.setViewport = desktop.images.SetViewport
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
	if d.workspace == nil {
		actions := LandingActions{
			OpenFolder: d.openFolder,
			CreateRepo: d.createRepo,
			SelectRepo: d.openRepository,
		}
		landingState(d.recent, actions, d.errorText, d.loading)(c)
		return
	}
	workspaceView(c, d.workspace, d.page, d.selectedID, d.errorText, d.loading, workspaceActions{
		Back:         d.backToRecent,
		SetPage:      func(page workspacePage) { d.page = page },
		SelectAsset:  func(id int64) { d.selectedID = id },
		PlaceAsset:   d.placeAsset,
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

func (d *Desktop) placeAsset(imageID int64, width, height float32) {
	if d.workspace == nil {
		return
	}
	repository := d.workspace.Repository
	recent := d.recent
	d.startLoad(func(ctx context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		current, err := LoadWorkspace(repository)
		if err != nil {
			return nil, nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		x, y, err := nextCanvasPosition(current.Canvas, current.Viewport, width, height)
		if err != nil {
			return nil, nil, err
		}
		if err := d.images.PlaceImages(repository.Path, []int64{imageID}, x, y); err != nil {
			return nil, nil, fmt.Errorf("place image on canvas: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		for i := range current.Canvas.Images {
			if current.Canvas.Images[i].ID == imageID {
				current.Canvas.Images[i].Placed = true
				current.Canvas.Images[i].CanvasX = x
				current.Canvas.Images[i].CanvasY = y
			}
		}
		for i := range current.Assets {
			if current.Assets[i].ID == imageID {
				current.Assets[i].Placed = true
			}
		}
		return current, recent, nil
	})
}

func (d *Desktop) changeCamera(viewport service.Viewport) {
	if d.workspace == nil {
		return
	}
	repository := d.workspace.Repository
	d.workspace.Viewport = viewport
	d.queueCameraSave(cameraSave{
		repositoryPath: repository.Path,
		viewport:       viewport,
		generation:     d.currentGeneration(),
	})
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
	d.loading = true
	d.errorText = ""
	if d.dispatcher == nil {
		workspace, recent, err := d.runOperation(ctx, load)
		d.finishLoad(generation, workspace, recent, err)
		return
	}
	d.dispatcher.Invalidate()
	go func() {
		workspace, recent, err := d.runOperation(ctx, load)
		d.dispatch(generation, func() { d.finishLoad(generation, workspace, recent, err) })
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
	d.cameraMu.Lock()
	d.cameraPending = nil
	d.cameraMu.Unlock()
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
	d.cameraMu.Lock()
	d.cameraPending = nil
	d.cameraMu.Unlock()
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
	d.cameraMu.Lock()
	d.cameraPending = nil
	d.cameraMu.Unlock()
}

func (d *Desktop) queueCameraSave(save cameraSave) {
	d.cameraMu.Lock()
	d.cameraPending = &save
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
		d.cameraMu.Lock()
		save := d.cameraPending
		d.cameraPending = nil
		if save == nil {
			d.cameraRunning = false
			d.cameraMu.Unlock()
			return
		}
		d.cameraMu.Unlock()

		if !d.isCurrent(save.generation) {
			continue
		}
		d.operationMu.Lock()
		if !d.isCurrent(save.generation) {
			d.operationMu.Unlock()
			continue
		}
		err := d.setViewport(save.repositoryPath, save.viewport)
		d.operationMu.Unlock()
		if err != nil {
			d.dispatch(save.generation, func() { d.setError(fmt.Errorf("save canvas camera: %w", err)) })
		}
	}
}

func (d *Desktop) setError(err error) {
	if err == nil {
		d.errorText = ""
		return
	}
	d.errorText = "Workspace error: " + err.Error()
}
