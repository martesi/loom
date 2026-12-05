package nativeui

import (
	"context"
	"fmt"
	"image"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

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
	availabilityFilter  assetAvailabilityFilter
	tagFilterKey        int
	tagFilterCatalog    assetTagFilterCatalog
	selectedID          int64
	assetSort           assetSortOrder
	assetOrder          []int
	undatedAssetCount   bool
	errorText           string
	filterNotice        string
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
		repositories:     repoapp.New(picker),
		tagFilterCatalog: buildAssetTagFilterCatalog(nil),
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
	setAvailabilityFilter := d.availabilityFilterAction()
	setTagFilter := d.tagFilterAction()
	clearAssetFilters := d.clearAssetFiltersAction()
	ui.Box(c).Fill().Focusable().Label("Workspace page").Bind(&d.pageFocus).Children(func() {
		workspaceView(c, d.workspace, d.page, d.selectedID, errorText, d.loading, workspaceActions{
			Back:                   d.backToRecent,
			OpenCommandPalette:     openCommandPalette,
			CommandPaletteFocus:    &d.commandButtonFocus,
			SetPage:                d.changePage,
			SelectAsset:            d.selectAsset,
			PairingFilter:          d.pairingFilter,
			SetPairingFilter:       setPairingFilter,
			AvailabilityFilter:     d.availabilityFilter,
			SetAvailabilityFilter:  setAvailabilityFilter,
			TagFilterKey:           d.tagFilterKey,
			TagFilterCatalog:       d.tagFilterCatalog,
			SetTagFilter:           setTagFilter,
			ClearAssetFilters:      clearAssetFilters,
			ChangeCamera:           d.changeCamera,
			Repositories:           d.recent,
			SelectRepository:       selectRepository,
			OpenRecentRepositories: openRecentRepositories,
			AssetSort:              d.assetSort,
			AssetOrder:             d.assetOrder,
			UndatedAssetCount:      d.undatedAssetCount,
			SetAssetSort:           d.assetSortAction(),
			NavigateAsset:          d.relationshipNavigationAction(),
			FilterNotice:           d.filterNotice,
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
		if !d.selectedAssetMatchesFilters() {
			d.selectAsset(0)
		} else {
			d.previewStatus = previewViewState{Kind: previewViewLoading}
		}
	}
	if d.preview != nil {
		d.preview.setSelection(d.selectedID, d.selectedAssetIsVideo(), page == assetsPage)
	}
}

func (d *Desktop) selectedAssetMatchesFilters() bool {
	if d.workspace == nil || d.selectedID <= 0 {
		return false
	}
	for i := range d.workspace.Assets {
		asset := d.workspace.Assets[i]
		if asset.ID == d.selectedID {
			return d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
				d.tagFilterCatalog.matches(asset, d.tagFilterKey)
		}
	}
	return false
}

func (d *Desktop) selectAsset(id int64) {
	d.filterNotice = ""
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

func (d *Desktop) relationshipNavigationAction() func(int64) {
	if d.closed || d.loading || d.workspace == nil || d.workspace.Canvas == nil {
		return nil
	}
	generation := d.generation
	workspace := d.workspace
	repositoryPath := workspace.Repository.Path
	selectedID := d.selectedID
	if selectedID <= 0 {
		return nil
	}
	if _, selected := workspace.relations.endpoints[selectedID]; !selected {
		return nil
	}
	return func(id int64) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace == nil ||
			d.workspace != workspace || d.workspace.Repository.Path != repositoryPath ||
			d.selectedID != selectedID || id <= 0 {
			return
		}
		asset, active := d.workspace.relations.active[id]
		if !active {
			return
		}
		var clearedFilters []string
		if !d.pairingFilter.matches(asset) {
			d.pairingFilter = pairingAll
			clearedFilters = append(clearedFilters, "Pairing")
		}
		if !d.availabilityFilter.matches(asset) {
			d.availabilityFilter = availabilityAllActive
			clearedFilters = append(clearedFilters, "Source availability")
		}
		if !d.tagFilterCatalog.matches(asset, d.tagFilterKey) {
			d.tagFilterKey = 0
			clearedFilters = append(clearedFilters, "Asset tags")
		}
		// Cancel any preview inherited from the previous Assets selection before
		// switching the page. A late result must not briefly restore that image.
		d.selectAsset(0)
		d.changePage(assetsPage)
		d.selectAsset(id)
		d.filterNotice = relationshipFilterNotice(clearedFilters)
	}
}

func relationshipFilterNotice(filters []string) string {
	if len(filters) == 0 {
		return ""
	}
	return fmt.Sprintf("Cleared incompatible %s filters to show the related asset.", strings.Join(filters, ", "))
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
		if filter != d.pairingFilter {
			d.filterNotice = ""
		}
		d.pairingFilter = filter
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if filter.matches(asset) && d.availabilityFilter.matches(asset) &&
					d.tagFilterCatalog.matches(asset, d.tagFilterKey) {
					return
				}
				d.selectAsset(0)
				return
			}
		}
		d.selectAsset(0)
	}
}

func (d *Desktop) availabilityFilterAction() func(assetAvailabilityFilter) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(filter assetAvailabilityFilter) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || !filter.valid() {
			return
		}
		if filter != d.availabilityFilter {
			d.filterNotice = ""
		}
		d.availabilityFilter = filter
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if d.pairingFilter.matches(asset) && filter.matches(asset) &&
					d.tagFilterCatalog.matches(asset, d.tagFilterKey) {
					return
				}
				d.selectAsset(0)
				return
			}
		}
		d.selectAsset(0)
	}
}

func (d *Desktop) tagFilterAction() func(int) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(key int) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || key < 0 || key > len(d.tagFilterCatalog.options) || key == d.tagFilterKey {
			return
		}
		d.filterNotice = ""
		d.tagFilterKey = key
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
					d.tagFilterCatalog.matches(asset, key) {
					return
				}
				d.selectAsset(0)
				return
			}
		}
		d.selectAsset(0)
	}
}

func (d *Desktop) clearAssetFiltersAction() func() {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func() {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath {
			return
		}
		d.filterNotice = ""
		d.pairingFilter = pairingAll
		d.availabilityFilter = availabilityAllActive
		d.tagFilterKey = 0
		// Clearing only expands the offered rows. Keep any currently selected
		// asset and its cached preview; filter selection already clears a hidden
		// selection when it becomes hidden.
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
	if d.assetSort >= assetsNameAscending {
		d.assetOrder, d.undatedAssetCount = indexAssetsByName(d.workspace.Assets, d.assetSort)
		return
	}
	d.assetOrder, d.undatedAssetCount = indexAssetsByCreatedAt(d.workspace.Assets, d.assetSort)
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
