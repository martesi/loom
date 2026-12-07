package nativeui

import (
	"context"
	"image"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type uiDispatcher interface {
	Invalidate()
	Dispatch(func())
}

type windowDispatcher struct{ window *mygo.Window }

func (d windowDispatcher) Invalidate()            { d.window.Invalidate() }
func (d windowDispatcher) Dispatch(update func()) { d.window.Update(update) }

type Desktop struct {
	repositories *repoapp.Application
	dispatcher   uiDispatcher
	owner        *repositoryCommandOwner
	// workspaceLoader overrides the normal context-aware loader in focused tests.
	workspaceLoader            func(context.Context, repoapp.Repository) (*WorkspaceData, error)
	promptLibraryList          func(string) ([]service.PromptInfo, error)
	promptLibrary              promptLibraryState
	recent                     []repoapp.Repository
	recentWarning              string
	workspace                  *WorkspaceData
	page                       workspacePage
	assetStatus                assetStatusMode
	assetStatusVersion         uint64
	pairingFilter              assetPairingFilter
	availabilityFilter         assetAvailabilityFilter
	tagFilterKey               int
	tagFilterCatalog           assetTagFilterCatalog
	assetTagFilterKey          int
	assetTagFilterCatalog      assetTagFilterCatalog
	selectedID                 int64
	assetSort                  assetSortOrder
	assetOrder                 []int
	assetOrderStatus           assetStatusMode
	assetDetailsScroll         ui.ScrollState
	canvasRelScroll            ui.ScrollState
	undatedAssetCount          bool
	errorText                  string
	filterNotice               string
	loading                    bool
	closed                     bool
	palette                    CommandPaletteState
	pageFocus                  ui.Handle
	canvasHost                 ui.Handle
	canvasDrawnMu              sync.RWMutex
	canvasDrawnCurves          []canvasDrawnCurve
	arrangeCommandID           uint64
	arrangeCommandPath         string
	arrangeCommandGen          uint64
	arrangeStatus              string
	arrangeCommit              arrangeGeometryCommit
	arrangeCalculate           arrangeInputCalculator
	viewLayoutWidthSet         func(string, float64) error
	modeCommandID              uint64
	modeCommandPath            string
	modeCommandGen             uint64
	modeTarget                 string
	modeCommandRetry           bool
	modeRetry                  modeGeometryRetryState
	modeStatus                 string
	modeReconciliationRequired bool
	modeCommit                 arrangeGeometryCommit
	modeSettingsSet            func(string, string, string) error
	modeReload                 func(string) (*service.CanvasData, string, service.Viewport, bool, error)
	cameraIntentSequence       uint64
	modeLayoutCalculate        modeLayoutCalculator
	commandButtonFocus         ui.Handle
	paletteFromHeader          bool
	focusLanding               bool
	generation                 uint64
	cancel                     context.CancelFunc
	activeID                   uint64
	cameraCommandID            uint64
	cameraCommandPath          string
	cameraStatus               string
	shutdownDone               <-chan struct{}
	shutdownReady              chan struct{}
	noOwnerWork                sync.WaitGroup
	noOwnerWorkDone            <-chan struct{}
	preview                    *desktopPreview
	previewBitmap              *ui.Bitmap
	previewPixels              *image.RGBA
	previewStatus              previewViewState
	stateMu                    sync.Mutex
	uiMu                       sync.Mutex
	uiEffects                  []func()
	operationMu                sync.Mutex
	noticeMu                   sync.Mutex
	noticeQueued               bool
	pendingNotice              func()
}

type navigationKind uint8

const (
	navigationReplace navigationKind = iota
	navigationSwitch
	navigationBackToRecent
)

type navigationTransition struct {
	kind navigationKind
}

type desktopNavigationResult struct {
	transition navigationTransition
	generation uint64
	payload    desktopNavigationPayload
}

type desktopNavigationPayload struct {
	workspace *WorkspaceData
	recent    []repoapp.Repository
	err       error
}

func NewDesktop(picker repoapp.DirectoryPicker) *Desktop {
	desktop := &Desktop{
		repositories:          repoapp.New(picker),
		tagFilterCatalog:      buildAssetTagFilterCatalog(nil),
		assetTagFilterCatalog: buildAssetTagFilterCatalog(nil),
	}
	recent, err := desktop.repositories.ListRecent()
	desktop.recent = recent
	desktop.setRecentWarning(err)
	return desktop
}

// AttachWindow enables background database and native-dialog work to publish
// state on MyGo's UI thread. Preview work requires a dispatcher.
func (d *Desktop) AttachWindow(window *mygo.Window) {
	d.attachDispatcher(windowDispatcher{window: window})
	window.OnClosed(d.Close)
}

func (d *Desktop) attachDispatcher(dispatcher uiDispatcher) {
	if d.owner != nil || dispatcher == nil {
		return
	}
	d.dispatcher = dispatcher
	d.preview = newDesktopPreview(d)
	d.owner = newRepositoryCommandOwner(d.executeRepositoryCommand, d.dispatchCommandNotice, d.applyCommandOutcomeOnUI)
}

func (d *Desktop) View(c *ui.Context) {
	d.runOnUI(func() { d.viewOnUI(c) })
}

// viewOnUI and every inline Clicked callback it invokes share the outer UI
// boundary. Nested callbacks use direct methods and do not reacquire uiMu.
func (d *Desktop) viewOnUI(c *ui.Context) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyK, func() {
		d.runOnUI(func() {
			if !d.palette.Open {
				d.paletteFromHeader = false
			}
			d.openCommandPaletteOnUI()
		})
	})
	errorText := d.displayErrorText()
	if d.workspace == nil {
		actions := LandingActions{
			OpenFolder: d.openFolderOnUI,
			CreateRepo: d.createRepoOnUI,
			SelectRepo: d.openRepositoryOnUI,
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
		selectRepository = d.switchRecentRepositoryOnUI
		openCommandPalette = func() {
			d.paletteFromHeader = true
			d.openCommandPaletteOnUI()
		}
		openRecentRepositories = func() {
			if !d.closed && !d.loading {
				d.backToRecentOnUI()
			}
		}
	}
	var openPromptLibrary func()
	if !d.closed && !d.loading && d.dispatcher != nil {
		openPromptLibrary = d.openPromptLibraryOnUI
	}
	setPairingFilter := d.pairingFilterActionOnUI()
	setAvailabilityFilter := d.availabilityFilterActionOnUI()
	setTagFilter := d.tagFilterActionOnUI()
	setAssetStatus := d.assetStatusActionOnUI()
	selectAsset := d.selectAssetActionOnUI()
	clearAssetFilters := d.clearAssetFiltersActionOnUI()
	assetTagCatalog := d.currentAssetTagCatalog()
	assetTagKey := d.currentAssetTagKey()
	arrangeEnabled := d.canArrangeOnUI(c)
	var arrange func()
	if arrangeEnabled {
		arrange = func() { d.arrangeCanvasOnUI(c) }
	}
	modeReady := d.canChangeCanvasModeOnUI(c)
	var changeMode func(string)
	if modeReady {
		changeMode = func(target string) { d.changeCanvasModeOnUI(target, c) }
	}
	var fitCamera func()
	if d.canFitCanvasOnUI(c) {
		fitCamera = func() { d.fitCanvasOnUI(c) }
	}
	var changeCamera func(service.Viewport)
	if !d.modeReconciliationRequired {
		changeCamera = d.changeCameraOnUI
	}
	var reloadCanvas func()
	if d.canReloadCanvasModeOnUI() {
		reloadCanvas = d.reloadCanvasModeOnUI
	}
	ui.Box(c).Fill().Focusable().Label("Workspace page").Bind(&d.pageFocus).Children(func() {
		workspaceView(c, d.workspace, d.page, d.selectedID, errorText, d.loading, workspaceActions{
			Back:                   d.backToRecentOnUI,
			OpenCommandPalette:     openCommandPalette,
			CommandPaletteFocus:    &d.commandButtonFocus,
			SetPage:                d.changePageOnUI,
			SelectAsset:            selectAsset,
			AssetStatus:            d.assetStatus,
			SetAssetStatus:         setAssetStatus,
			PairingFilter:          d.pairingFilter,
			SetPairingFilter:       setPairingFilter,
			AvailabilityFilter:     d.availabilityFilter,
			SetAvailabilityFilter:  setAvailabilityFilter,
			TagFilterKey:           assetTagKey,
			TagFilterCatalog:       assetTagCatalog,
			SetTagFilter:           setTagFilter,
			ClearAssetFilters:      clearAssetFilters,
			ChangeCamera:           changeCamera,
			ModeReady:              modeReady,
			ChangeMode:             changeMode,
			ModeStatus:             d.modeStatus,
			ReconciliationRequired: d.modeReconciliationRequired,
			ReloadCanvas:           reloadCanvas,
			Fit:                    fitCamera,
			CanvasInteractive:      !d.modeReconciliationRequired,
			CanvasHost:             &d.canvasHost,
			CameraStatus:           d.cameraStatus,
			Arrange:                arrange,
			ArrangeEnabled:         arrangeEnabled,
			ArrangeStatus:          d.arrangeStatus,
			RecordCanvasCurves:     d.recordCanvasDrawnCurves,
			Repositories:           d.recent,
			SelectRepository:       selectRepository,
			OpenRecentRepositories: openRecentRepositories,
			OpenPromptLibrary:      openPromptLibrary,
			AssetSort:              d.assetSort,
			AssetOrder:             d.assetOrder,
			AssetOrderStatus:       d.assetOrderStatus,
			AssetDetailsScroll:     &d.assetDetailsScroll,
			CanvasRelScroll:        &d.canvasRelScroll,
			UndatedAssetCount:      d.undatedAssetCount,
			SetAssetSort:           d.assetSortActionOnUI(),
			NavigateAsset:          d.relationshipNavigationActionOnUI(),
			FilterNotice:           d.filterNotice,
		}, previewPane{Bitmap: d.previewBitmap, Status: d.previewStatus})
	})
	d.renderCommandPalette(c)
	d.renderPromptLibrary(c)
}

func (d *Desktop) openCommandPalette() {
	d.runOnUI(d.openCommandPaletteOnUI)
}

func (d *Desktop) openCommandPaletteOnUI() {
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
	boundedQuery, queryTooLong := boundedPaletteInput(d.palette.Query)
	assetMode := !queryTooLong && strings.HasPrefix(strings.TrimSpace(boundedQuery), "@")
	assetQuery := paletteQuery(boundedQuery)
	assetRepositoryID, assetRequestID := "", ""
	if d.workspace != nil {
		assetRepositoryID = d.workspace.Repository.Path
		assetRequestID = "workspace-active-" + strconv.FormatUint(d.generation, 10)
	}
	d.palette.AssetRepositoryID = assetRepositoryID
	d.palette.AssetRequestID = assetRequestID
	activeAssetsOnly := assetMode && assetQuery == "" && ready
	var assets []PaletteAsset
	var assetIDs map[string]int64
	if activeAssetsOnly {
		assets, assetIDs = d.activePaletteAssets()
	}
	generation := d.generation
	CommandPalette(c, &d.palette, CommandPaletteData{
		OwnerGeneration:         d.generation,
		OwnerGenerationRequired: true,
		Actions:                 actions,
		Assets:                  assets,
		AssetRepositoryID:       assetRepositoryID,
		AssetQuery:              assetQuery,
		AssetRequestID:          assetRequestID,
		ActiveAssetsOnly:        activeAssetsOnly,
		AssetSearchUnavailable:  !activeAssetsOnly,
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
				d.changePageOnUI(assetsPage)
				d.pageFocus.Focus(c)
			case "open-canvas":
				d.changePageOnUI(canvasPage)
				d.pageFocus.Focus(c)
			case "recent-repositories":
				d.focusLanding = true
				d.backToRecentOnUI()
			}
		},
		ChooseAsset: func(asset PaletteAsset) {
			id, found := assetIDs[asset.ID]
			if !found || !d.isCurrent(generation) || d.loading || d.workspace == nil ||
				d.workspace.Repository.Path != assetRepositoryID {
				return
			}
			if d.assetStatus != assetStatusActive {
				d.setAssetStatusOnUI(assetStatusActive)
			}
			d.changePageOnUI(assetsPage)
			d.selectAssetOnUI(id)
			d.pageFocus.Focus(c)
		},
	})
}

func (d *Desktop) activePaletteAssets() ([]PaletteAsset, map[string]int64) {
	if d.workspace == nil {
		return nil, nil
	}
	// Reuse the loaded Status=active snapshot; never start an all-status catalog
	// query from the native palette.
	assets := make([]PaletteAsset, 0, len(d.workspace.Assets))
	assetIDs := make(map[string]int64, len(d.workspace.Assets))
	for _, row := range d.workspace.Assets {
		if row.ID <= 0 || row.Archived || row.Trashed || !d.pairingFilter.matches(row) ||
			!d.availabilityFilter.matches(row) || !d.tagFilterCatalog.matches(row, d.tagFilterKey) {
			continue
		}
		id := strconv.FormatInt(row.ID, 10)
		assets = append(assets, PaletteAsset{
			ID: id, FileName: row.FileName, FilePath: row.FilePath,
			Tags: append([]string(nil), row.Tags...),
		})
		assetIDs[id] = row.ID
		if len(assets) > commandPaletteMaxResults {
			break
		}
	}
	return assets, assetIDs
}

func (d *Desktop) resetCommandPalette() {
	d.palette = CommandPaletteState{}
	d.paletteFromHeader = false
}

func (d *Desktop) switchRecentRepository(path string) {
	d.runOnUI(func() { d.switchRecentRepositoryOnUI(path) })
}

func (d *Desktop) switchRecentRepositoryOnUI(path string) {
	if d.closed || d.loading || d.owner == nil || d.dispatcher == nil || d.workspace == nil || path == "" || path == d.workspace.Repository.Path {
		return
	}
	d.openRepositoryForSwitchOnUI(path)
}

func (d *Desktop) changePage(page workspacePage) {
	d.runOnUI(func() { d.changePageOnUI(page) })
}

func (d *Desktop) changePageOnUI(page workspacePage) {
	d.page = page
	if page == assetsPage && d.selectedID > 0 {
		if !d.selectedAssetMatchesFilters() {
			d.selectAssetOnUI(0)
		} else {
			d.previewStatus = previewViewState{Kind: previewViewLoading}
		}
	}
	if d.preview != nil {
		d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), page == assetsPage, d.assetStatusVersion))
	}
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
