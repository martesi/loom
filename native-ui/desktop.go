package nativeui

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type desktopLoad func() (*WorkspaceData, []repoapp.Repository, error)

type Desktop struct {
	repositories *repoapp.Application
	images       *service.ImageService
	window       *mygo.Window
	recent       []repoapp.Repository
	workspace    *WorkspaceData
	page         workspacePage
	selectedID   int64
	errorText    string
	loading      bool
}

func NewDesktop(picker repoapp.DirectoryPicker) *Desktop {
	desktop := &Desktop{
		repositories: repoapp.New(picker),
		images:       &service.ImageService{},
	}
	recent, err := desktop.repositories.ListRecent()
	desktop.recent = recent
	desktop.setError(err)
	return desktop
}

// AttachWindow enables background database and native-dialog work to publish
// state on MyGo's UI thread. Tests leave it nil for synchronous UI actions.
func (d *Desktop) AttachWindow(window *mygo.Window) { d.window = window }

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
	d.startLoad(func() (*WorkspaceData, []repoapp.Repository, error) {
		repository, err := d.repositories.Open(path)
		if err != nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		return workspace, recent, err
	})
}

func (d *Desktop) openFolder() {
	d.startLoad(func() (*WorkspaceData, []repoapp.Repository, error) {
		repository, err := d.repositories.OpenFolder()
		if err != nil || repository == nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
			return nil, nil, err
		}
		recent, err := d.repositories.ListRecent()
		return workspace, recent, err
	})
}

func (d *Desktop) createRepo() {
	d.startLoad(func() (*WorkspaceData, []repoapp.Repository, error) {
		repository, err := d.repositories.CreateRepo()
		if err != nil || repository == nil {
			return nil, nil, err
		}
		workspace, err := LoadWorkspace(*repository)
		if err != nil {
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
	repository := d.workspace.Repository
	d.startLoad(func() (*WorkspaceData, []repoapp.Repository, error) {
		if err := d.images.PlaceImages(repository.Path, []int64{imageID}, 80, 80); err != nil {
			return nil, nil, fmt.Errorf("place image on canvas: %w", err)
		}
		workspace, err := LoadWorkspace(repository)
		if err != nil {
			return nil, nil, err
		}
		return workspace, d.recent, nil
	})
}

func (d *Desktop) changeCamera(viewport service.Viewport) {
	if d.workspace == nil {
		return
	}
	repository := d.workspace.Repository
	d.startLoad(func() (*WorkspaceData, []repoapp.Repository, error) {
		if err := d.images.SetViewport(repository.Path, viewport); err != nil {
			return nil, nil, fmt.Errorf("save canvas camera: %w", err)
		}
		workspace, err := LoadWorkspace(repository)
		if err != nil {
			return nil, nil, err
		}
		return workspace, d.recent, nil
	})
}

func (d *Desktop) backToRecent() {
	d.workspace = nil
	d.selectedID = 0
	d.page = assetsPage
	d.errorText = ""
	if d.window == nil {
		d.refreshRecent()
		return
	}
	d.loading = true
	d.window.Invalidate()
	go func() {
		recent, err := d.repositories.ListRecent()
		d.window.Update(func() {
			d.loading = false
			d.recent = recent
			d.setError(err)
		})
	}()
}

func (d *Desktop) refreshRecent() {
	recent, err := d.repositories.ListRecent()
	d.recent = recent
	d.setError(err)
}

func (d *Desktop) startLoad(load desktopLoad) {
	if d.loading {
		return
	}
	d.loading = true
	d.errorText = ""
	if d.window == nil {
		workspace, recent, err := load()
		d.finishLoad(workspace, recent, err)
		return
	}
	d.window.Invalidate()
	go func() {
		workspace, recent, err := load()
		d.window.Update(func() { d.finishLoad(workspace, recent, err) })
	}()
}

func (d *Desktop) finishLoad(workspace *WorkspaceData, recent []repoapp.Repository, err error) {
	d.loading = false
	if err != nil {
		d.setError(err)
		return
	}
	if workspace != nil {
		if d.workspace == nil {
			d.selectedID = 0
			d.page = assetsPage
		}
		d.workspace = workspace
	}
	if recent != nil {
		d.recent = recent
	}
	d.errorText = ""
}

func (d *Desktop) setError(err error) {
	if err == nil {
		d.errorText = ""
		return
	}
	d.errorText = "Could not load repository: " + err.Error()
}
