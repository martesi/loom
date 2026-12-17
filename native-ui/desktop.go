package nativeui

import (
	"context"
	"image"
	"slices"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type uiDispatcher interface {
	Invalidate()
	Dispatch(func())
}

type windowDispatcher struct{ window *mygo.Window }

func (d windowDispatcher) Invalidate() {
	d.window.Invalidate()
}
func (d windowDispatcher) Dispatch(update func()) { d.window.Update(update) }

type Desktop struct {
	presentations        map[*desktopPresentation]struct{}
	mediaPicker          mediaPicker
	mediaPickerPending   bool
	repositories         *repoapp.Application
	dispatcher           uiDispatcher
	owner                *repositoryCommandOwner
	fileClipboard        fileClipboard
	clipboardStageDir    string
	clipboardCopyPending bool
	clipboardStaged      service.ClipboardCopy // Protected by stateMu until the UI or Close takes it.

	clipboardCopySequence uint64

	// workspaceLoader overrides the normal context-aware loader in focused tests.
	workspaceLoader            func(context.Context, repoapp.Repository) (*WorkspaceData, error)
	inspector                  *inspectorState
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
	assetTagCatalogRequest     *assetTagCatalogRequest
	assetTagCatalogWorker      bool
	assetTagCatalogRevision    uint64
	assetTagFilterKey          int
	assetTagFilterCatalog      assetTagFilterCatalog
	savedAssetTag              *assetSavedTag
	selectedID                 int64
	selectedCanvasEdges        []int64
	selectedCanvasIDs          []int64
	selectedAssetIDs           []int64
	assetSelectionAnchor       int64
	canvasPointer              canvasPointerGesture
	pendingCanvasMove          *canvasPointerGesture
	canvasMarquee              *canvasMarqueeSelection
	canvasDrawers              canvasDrawerState
	focusCanvas                bool
	restoreCanvasFocus         bool
	assetFolder                *assetFolderView
	assetFolderMove            *assetFolderMoveState
	folderCreate               *assetFolderCreate
	assetFolderFocus           *assetFolderView
	assetCompression           *assetCompressionDialog
	assetFolderRename          *assetFolderRenameDialog
	assetFolderReveal          *assetFolderReveal
	assetSort                  assetSortOrder
	assetOrder                 []int
	assetOrderStatus           assetStatusMode
	assetDetailsScroll         *ui.ScrollState
	assetGallery               bool
	assetSearch                string
	assetSearchFocus           ui.Element
	assetSearchResults         *assetSearchResults
	focusAssetSearch           bool
	galleryOptions             assetGalleryOptions
	assetViews                 assetSavedViewsState
	canvasRelScroll            *ui.ScrollState
	canvasDismissedNotice      string
	undatedAssetCount          bool
	revealNotice               *ui.Signal[revealErrorNotice]
	errorText                  string
	filterNotice               string
	loading                    bool
	closed                     bool
	palette                    CommandPaletteState
	assetFileActionRevision    uint64
	paletteContextRevision     uint64
	paletteRecentIDs           []string
	palettePendingCamera       map[uint64]string
	palettePendingArrange      map[uint64]string
	paletteAssetSearch         paletteAssetSearchState
	paletteAssetSearchLoad     paletteAssetSearchLoader
	paletteRescanPending       bool
	cacheInvalidating          bool
	paletteRescanError         string
	paletteRescanRequest       uint64
	paletteRescanCommandID     uint64
	paletteRescanCancel        context.CancelFunc
	paletteRescan              paletteRescanOperation
	rescanSettingsSeq          map[SettingKey]uint64 // Settled setting sequences when the active rescan started.
	paletteDismissedFromHeader bool
	paletteOpenSequence        uint64
	appearance                 desktopAppearance
	sharedAppearance           *desktopAppearance
	shortcuts                  desktopShortcuts
	sharedShortcuts            *desktopShortcuts
	settingsShortcutRevision   uint64
	settingsOpen               bool
	settingsSession            uint64
	settingsState              SettingsViewState
	settingsSnapshot           SettingsSnapshot
	settingsLoadID             uint64
	settingsPendingSaves       int
	settingsSaving             map[SettingKey]uint64
	settingsSet                func(string, string, string) error
	settingsGet                func(string, string) (string, error)
	settingsQueueMu            sync.Mutex
	settingsQueue              []settingsQueueOperation
	settingsQueueRunning       bool
	settingsQueueSequence      uint64
	settingsShutdownErrors     map[uint64]error
	settingsWorkspaceSequence  map[SettingKey]uint64
	settingsReturnFocus        *ui.Element
	settingsPaletteRecentID    string
	repositoryActionsFocus     ui.Element
	pageFocus                  ui.Element
	canvasHost                 ui.Element
	canvasCardFocus            ui.Element
	canvasEdgeFocus            canvasKeyboardEdgeFocus
	canvasConnect              canvasConnectState
	canvasLinkPreference       canvasLinkPreference
	canvasLinkFocusRequest     canvasLinkFocusTarget
	assetRowFocus              ui.Element
	canvasContextMenu          *canvasContextMenu
	canvasCurveObserver        func([]canvasDrawnCurve)
	arrangeCommandID           uint64
	assetLifecycleCommandID    uint64
	trashConfirmation          *assetTrashConfirmation
	arrangeCommandPath         string
	arrangeCommandGen          uint64
	arrangeStatus              string
	arrangeCommit              arrangeGeometryCommit // Optional pre-commit test hook; it does not replace the atomic write.
	arrangeCalculate           arrangeInputCalculator
	arrangeReload              func(string) (*service.CanvasData, error)
	viewLayoutWidthSet         func(string, float64) error // Optional pre-commit test hook; the atomic write remains authoritative.
	modePrecompute             canvasModePrecompute
	modeCommandID              uint64
	modeCommandPath            string
	modeCommandGen             uint64
	modeTarget                 string
	modeCommandRetry           bool
	modeRetry                  modeGeometryRetryState
	modeStatus                 string
	modeReconciliationRequired bool
	modeCommit                 arrangeGeometryCommit              // Optional pre-commit test hook; it does not replace the atomic write.
	modeSettingsSet            func(string, string, string) error // Optional pre-commit test hook; the atomic write remains authoritative.
	modeReload                 func(string) (*service.CanvasData, string, service.Viewport, bool, error)
	cameraIntentSequence       uint64
	pendingCanvasFit           canvasFitKey
	canvasPoseRevision         uint64
	canvasFitFocusReady        bool
	modeLayoutCalculate        modeLayoutCalculator
	commandButtonFocus         ui.Element
	paletteFromHeader          bool
	workspacePicker            repoapp.DirectoryPicker
	repositoryPickerPending    bool
	openRepositoryWindow       func(string, func()) error
	windowFocusRequest         uint64
	windowFocusNotice          *repositoryFocusNotice
	repoWindowIsOpen           func(string) bool
	repoSwitcherOpen           bool
	repoSwitcherFocus          ui.Element
	repoSwitcherRefresh        uint64
	claimRepositoryWindow      func(context.Context, string) (bool, error)
	repositoryWindowChanged    func(repoapp.Repository)
	generation                 uint64
	repositorySessionID        uint64 // Advances when the mounted repository changes, not on failed navigation.
	cancel                     context.CancelFunc
	activeID                   uint64
	cameraCommandID            uint64
	cameraCommandPath          string
	cameraStatus               string
	shutdownDone               <-chan struct{}
	shutdownReady              chan struct{}
	noOwnerWork                sync.WaitGroup
	noOwnerWorkPending         int
	noOwnerWorkDone            <-chan struct{}
	lightbox                   *lightboxState
	lightboxInfoOpen           bool
	lightboxPreview            *desktopPreview
	preview                    *desktopPreview
	previewBitmap              *ui.Bitmap
	previewPixels              *image.RGBA
	previewStatus              previewViewState
	posterSource               posterScope
	canvasPosterDemand         canvasAndDrawerPosterDemand
	retainedPosters            map[canvasPosterKey]retainedPoster
	canvasPosterBitmaps        map[canvasPosterKey]*ui.Bitmap
	canvasPosterRevision       uint64
	canvasPosterPromotions     map[canvasPosterKey]*canvasPosterPromotion
	canvasPosterRequest        canvasPosterProjection
	canvasDetailZoom           canvasDetailZoom
	canvasDetailNotice         canvasPosterProjection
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
	navigationNativeMediaImport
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
	desktop := newDesktop(picker)
	recent, err := desktop.repositories.ListRecent()
	desktop.recent = recent
	desktop.setRecentWarning(err)
	return desktop
}

func newDesktop(picker repoapp.DirectoryPicker) *Desktop {
	return &Desktop{
		repositories:           repoapp.New(picker),
		workspacePicker:        picker,
		assetGallery:           !extendedWorkspace,
		appearance:             loadDesktopAppearance(),
		shortcuts:              loadDesktopShortcuts(),
		tagFilterCatalog:       buildAssetTagFilterCatalog(nil),
		assetTagFilterCatalog:  buildAssetTagFilterCatalog(nil),
		paletteContextRevision: 1,
	}
}

// AttachWindow enables background database and native-dialog work to publish
// state on MyGo's UI thread. Preview work requires a dispatcher.
func (d *Desktop) AttachWindow(window *mygo.Window) {
	d.mediaPicker = windowMediaPicker(window)
	d.fileClipboard = mygoFileClipboard{}
	d.clipboardStageDir = clipboardStageDirectory()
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

func (d *Desktop) View() {
	d.viewPresentation(nativeQuestionMark(d))
}

// viewOnUI and every inline Clicked callback it invokes share the outer UI
// boundary. Nested callbacks use direct methods and do not reacquire uiMu.
func (d *Desktop) viewOnUI(questionMark func() bool, presentation ...*desktopPresentation) {
	c := ui.Current()
	if d.revealNotice == nil {
		d.revealNotice = ui.NewSignal(revealErrorNotice{})
	}
	if len(presentation) == 0 {
		applyDesktopAppearance(c, d.appearanceState().values)
	}
	d.canvasDrawers.compact = c.Size().Peek().Width <= canvasDrawerCompactViewport
	d.syncCanvasDrawersOnUI()
	d.dismissStaleCanvasContextMenuOnUI()
	d.installWorkspaceSettingsShortcut()
	if extendedWorkspace {
		d.onCustomizableShortcut("show-commands", func() {
			d.runOnUI(func() {
				if d.folderCreate != nil {
					return
				}
				if !d.palette.Open {
					d.paletteFromHeader = false
				}
				d.openCommandPaletteOnUI()
			})
		})
	}
	d.onCustomizableShortcut("toggle-assets", func() {
		d.runOnUI(func() {
			if !d.competingTrashModalOnUI() && d.trashConfirmation == nil && d.canvasContextMenu == nil {
				// The live shortcut latches the panel even if it is already peeking.
				if !extendedWorkspace && d.canvasDrawers.assetsOpen && !d.focusCanvas {
					d.canvasDrawers.floating.peek = false
					return
				}
				d.setCanvasDrawerOpenOnUI(false, !extendedWorkspace || !d.canvasDrawers.assetsOpen)
			}
		})
	})
	d.installCanvasConnectShortcuts()
	if extendedWorkspace {
		d.onCustomizableShortcut("toggle-inspector", func() {
			d.runOnUI(func() {
				if d.folderCreate != nil || d.palette.Open || d.settingsOpen || d.trashConfirmation != nil {
					return
				}

				if d.inspectorModalOnUI() && (!d.inspector.busy || len(d.inspector.records) == 0) {
					d.closeInspectorOnUI()
					return
				}
				if d.canvasDrawersAvailableOnUI() {
					d.setCanvasDrawerOpenOnUI(true, !d.canvasDrawers.inspectorOpen)
				} else {
					d.openInspectorOnUI(d.inspectorScopeOnUI(), "")
				}
			})
		})
	}
	// GTK can report Shift+Slash for a layout's literal slash. The default
	// help shortcut uses the layout's actual symbol when it is available.
	helpShortcut, _ := d.effectiveShortcut("show-shortcuts")
	if questionMark == nil || helpShortcut != customizableShortcuts["show-shortcuts"] {
		d.onCustomizableShortcut("show-shortcuts", func() {
			d.runOnUI(d.openKeyboardSettingsOnUI)
		})
	}
	d.onCustomizableShortcut("auto-arrange-active", func() {
		d.runOnUI(func() {
			if d.page == canvasPage && d.canOpenWorkspaceSettingsOnUI() {
				d.runPaletteActionOnUI("auto-arrange-active")
			}
		})
	})
	errorText := d.displayErrorText()
	if !d.posterScopeCurrentOnUI(d.posterSource) {
		d.clearPostersOnUI()
	}
	if d.workspace == nil {
		d.pendingCanvasFit = canvasFitKey{}
		d.canvasFitFocusReady = false
		d.folderCreate = nil
		d.assetFolderFocus = nil
		d.closeInspectorOnUI()
		d.canvasPointer = canvasPointerGesture{}
		actions := LandingActions{
			OpenFolder: d.openFolder,
			CreateRepo: d.createRepo,
			SelectRepo: d.openRepository,
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Focusable().Label("Recent repositories").Ref(&d.pageFocus).OnKey(d.workspaceActionNoticeKey).Children(func() {
			if len(presentation) != 0 {
				ui.Dynamic(func() {
					state := presentation[0].landing.Get()
					landingState(state.recent, actions, state.error, state.loading)()
				})
			} else {
				landingState(d.recent, actions, errorText, d.loading)()
			}
			d.renderWorkspaceActionFailure(presentation...)
		})
		if len(presentation) == 0 {
			d.renderCommandPalette()
		}
		if len(presentation) == 0 && d.settingsOpen {
			snapshot := d.desktopSettingsSnapshotOnUI()
			d.renderSettingsModal(func() *SettingsSnapshot { return &snapshot.data })
		}
		return
	}
	d.installRepositoryHistoryShortcuts()
	d.runPendingCanvasFitOnUI()
	d.installCanvasViewShortcuts()
	d.installAssetLayoutShortcuts()
	var selectionGeometry func(string)
	if d.canvasSelectionGeometryReadyOnUI() {
		selectionGeometry = func(action string) { d.canvasSelectionGeometryOnUI(action) }
	}
	d.ensurePreviewBitmap()
	var importMedia func()
	if len(presentation) != 0 || !d.mediaPickerPending && d.mediaPickerReadyOnUI() {
		importMedia = d.assetUIAction(d.importMediaOnUI)
	}
	d.registerFileClipboardShortcuts()
	var selectRepository func(string)
	var refreshRepositorySwitcher func()
	var openCommandPalette func()
	if !d.closed && d.owner != nil && d.dispatcher != nil {
		if !d.loading || len(presentation) != 0 {
			selectRepository = desktopOnUI(d, d.switchRecentRepositoryOnUI)
			refreshRepositorySwitcher = d.refreshRepoSwitcherOnUI
		}
	}
	if !d.closed && !d.loading && d.owner != nil && d.dispatcher != nil {
		openCommandPalette = func() {
			d.runOnUI(func() {
				d.paletteFromHeader = true
				d.openCommandPaletteOnUI()
			})
		}
	}
	setPairingFilter := d.pairingFilterActionOnUI()
	setAvailabilityFilter := d.availabilityFilterActionOnUI()
	setTagFilter := d.tagFilterActionOnUI()
	setAssetStatus := d.assetStatusActionOnUI()
	selectAsset := desktopOnUI(d, d.selectAssetActionOnUI())
	canvasPointer, observeCanvasPointer := d.canvasPointerInputOnUI()
	clearAssetFilters := d.clearAssetFiltersActionOnUI()
	assetTagCatalog := d.currentAssetTagCatalog()
	assetTagKey := d.currentAssetTagKey()
	arrangeEnabled := d.canArrangeOnUI() && d.paletteCanvasHasItems()
	var arrange func()
	if arrangeEnabled {
		arrange = func() { d.arrangeCanvasOnUI() }
	}
	modeReady := d.canChangeCanvasModeOnUI() || len(presentation) != 0
	var changeMode func(string)
	if modeReady {
		changeMode = func(target string) { d.runOnUI(func() { d.changeCanvasModeOnUI(target) }) }
	}
	var fitCamera func()
	if d.canFitCanvasOnUI() {
		fitCamera = func() { d.fitCanvasOnUI() }
	}
	var fitSelection func()
	if _, ok := d.fitSelectionViewportOnUI(); ok {
		fitSelection = func() { d.fitSelectionOnUI() }
	}
	var toggleFocusCanvas func()
	if d.canToggleFocusCanvasOnUI() {
		toggleFocusCanvas = func() { d.runOnUI(func() { d.toggleFocusCanvasOnUI() }) }
	}
	var reloadCanvas func()
	if d.canReloadCanvasModeOnUI() {
		reloadCanvas = d.reloadCanvasModeOnUI
	}
	focusCanvas := d.focusCanvas
	page := ui.Box()
	if canvasFitsByPosition {
		// Do not reuse the landing page's mount and focus state.
		page.Key("workspace-page")
	}
	page.Style(s.Width(s.Fill), s.Height(s.Fill)).Focusable().Label("Workspace page").Ref(&d.pageFocus)
	page.OnKey(d.workspaceActionNoticeKey)
	if canvasFitsByPosition && d.canUseCanvasViewShortcutsOnUI(c) {
		// GTK raw keys reach the workspace's focus chain, not a window shortcut.
		page.AutoFocus()
	}
	poster := d.canvasPosterOnUI
	var posterRevision func() uint64
	var frame func() canvasFrameState
	var drawers func() canvasDrawerView
	var drawerActions func() canvasDrawerActions
	var selectAssets func(bool, int64) bool
	var canvasModeReady, canvasFitReady, canvasResetReady, modeIndicatorVisible func() bool
	renderCanvasMenu := d.renderCanvasContextMenu
	if len(presentation) != 0 {
		p := presentation[0]
		selectAssets = func(drawer bool, id int64) bool {
			snapshot := p.assetSelection.Get()
			if drawer {
				return slices.Contains(snapshot.drawer, id)
			}
			return snapshot.primary == id || slices.Contains(snapshot.main, id) || slices.Contains(snapshot.canvas, id)
		}
		poster = func(key canvasPosterKey) *ui.Bitmap {
			if bitmap := p.posters.Get().bitmaps[key]; bitmap != nil {
				return bitmap
			}
			// Cards mount before the first paint publishes viewport demand.
			return d.retainedPosterOnUI(key)
		}
		posterRevision = func() uint64 { return p.posters.Get().revision }
		frame = p.canvas.Get
		drawers, drawerActions = p.drawers.Get, func() canvasDrawerActions {
			actions := d.canvasDrawerActionsOnUI()
			if actions.renderInspector != nil {
				actions.renderInspector = func(_ []int64) { d.renderPinnedCanvasInspector(p.inspector.Get, poster) }
			}
			return actions
		}
		renderCanvasMenu = func() {
			ui.DynamicOn(p.contextMenu.Get, func(menu *canvasContextMenu) {
				if menu != nil {
					d.renderCanvasContextMenu()
				}
			})
		}
		afterCanvasLayout := func(check func() bool) func() bool {
			return func() bool {
				p.surface.Get()
				if !d.canvasHost.Valid() {
					return false
				}
				d.canvasHost.Size().Get()
				return check()
			}
		}
		if modeID := d.modeCommandID; modeID != 0 {
			modeIndicatorVisible = func() bool { return p.modeIndicator.Get() == modeID }
		}
		modeReadyAfterLayout := afterCanvasLayout(d.canChangeCanvasModeOnUI)
		canvasModeReady = func() bool {
			p.modeStartBlocked.Get()
			return modeReadyAfterLayout()
		}
		canvasFitReady = afterCanvasLayout(d.canFitCanvasOnUI)
		canvasResetReady = afterCanvasLayout(d.canNavigateCanvasCameraOnUI)
	}
	page.OnKey(d.handleAssetTrashKey).ObserveInput(func(event ui.InputEvent) {
		if observeCanvasPointer != nil {
			observeCanvasPointer(event)
		}
		d.observeKeyboardHelp(event, questionMark)
		d.observeCanvasFitKeys(c, event)
	}).Children(func() {
		trashAction := trashAssetsAction
		if d.trashViewOnUI() {
			trashAction = restoreAssetsAction
		}
		var updateTrash func()
		if len(d.trashTargetsOnUI(trashAction)) > 0 {
			updateTrash = func() { d.requestTrashActionOnUI(trashAction) }
		}
		var purgeTrash func()
		if len(d.trashTargetsOnUI(purgeAssetsAction)) > 0 {
			purgeTrash = func() { d.requestTrashActionOnUI(purgeAssetsAction) }
		}
		var retryTrashCleanup func()
		if d.assetLifecycleReadyOnUI() && len(d.workspace.PendingTrashCleanup) > 0 {
			retryTrashCleanup = d.requestTrashCleanupOnUI
		}
		actions := workspaceActions{
			Back:                   d.backToRecent,
			OpenCommandPalette:     openCommandPalette,
			CanvasAction:           func(id string) { d.runOnUI(func() { d.runPaletteActionOnUI(id) }) },
			CanvasShortcut:         d.canvasControlShortcut,
			CanvasDismissedNotice:  &d.canvasDismissedNotice,
			CanvasCanReset:         d.canNavigateCanvasCameraOnUI(),
			CanvasResetReady:       canvasResetReady,
			CanvasCanConnect:       d.canEditCanvasRelationshipsOnUI(d.canvasPointerScopeOnUI()),
			CanvasConnectAction:    func(tool canvasConnectTool) { d.runOnUI(func() { d.setCanvasLinkDirectionOnUI(tool) }) },
			CanvasLinkControl:      func() { d.runOnUI(d.toggleCanvasLinkControlOnUI) },
			CanvasLinkFocus:        d.takeCanvasLinkFocusOnUI,
			CanvasAssetsOpen:       d.canvasDrawers.assetsVisible,
			CanvasInspectorOpen:    d.canvasDrawers.inspectorVisible || d.inspectorModalOnUI(),
			AssetsOwnSelection:     d.inspectorUsesAssetsSelectionOnUI(),
			CommandPaletteFocus:    &d.commandButtonFocus,
			SetPage:                d.changePage,
			SelectAsset:            selectAsset,
			ClickAssetListRow:      d.clickAssetListRowActionOnUI(),
			AssetRowDrag:           d.bindAssetFolderDragOnUI,
			AssetRowMenu:           d.assetRowMenuOnUI,
			SelectedAssetIDs:       d.selectedAssetIDs,
			AssetSelected:          selectAssets,
			OpenLightbox:           desktopOnUI(d, d.lightboxOpenActionOnUI()),
			OpenInspector:          d.inspectorActionOnUI(),
			SetCanvasPosters:       d.setDrawnCanvasPosters,
			SetAssetsPosters:       d.assetsPosterDemandActionOnUI(),
			AssetsPoster:           d.assetPosterOnUI,
			CanvasPoster:           poster,
			CanvasPosterRevision:   posterRevision,
			CanvasFrame:            frame,
			CanvasDrawerState:      drawers,
			CanvasDrawerActions:    drawerActions,
			CanvasModeReady:        canvasModeReady,
			CanvasFitReady:         canvasFitReady,
			CanvasPromotedPoster:   d.canvasPosterForDraw,
			SelectedCanvasIDs:      d.selectedCanvasIDs,
			CanvasPointer:          canvasPointer,
			RenderCanvasMenu:       renderCanvasMenu,
			RenderCanvasEdgeKeys:   d.renderCanvasEdgeKeyboardOnUI,
			RenderCanvasConnect:    d.renderCanvasConnectTools,
			CanvasConnect:          d.canvasConnect.tool,
			Drawers:                d.canvasDrawerActionsOnUI(),
			CanvasDrop:             d.canvasExternalDropActionOnUI(),
			WorkspaceGeneration:    d.generation,
			CanvasCardFocus:        &d.canvasCardFocus,
			AssetRowFocus:          &d.assetRowFocus,
			CanvasGesture:          d.canvasPointer,
			CanvasNudge:            d.nudgeCanvasSelectionFromUI,
			CanvasResize:           d.canvasGeometryReadyOnUI(d.canvasPointerScopeOnUI()),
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
			ChangeMode:             changeMode,
			ModePendingTarget:      d.canvasModePendingTargetOnUI(),
			ModeIndicatorVisible:   modeIndicatorVisible,
			ModeStatus:             d.modeStatus,
			ReconciliationRequired: d.modeReconciliationRequired,
			ReloadCanvas:           reloadCanvas,
			Fit:                    fitCamera,
			FitSelection:           fitSelection,
			FocusCanvas:            focusCanvas && !d.repoSwitcherOpen,
			ToggleFocusCanvas:      toggleFocusCanvas,
			CanvasInteractive:      !d.modeReconciliationRequired,
			CanvasHost:             &d.canvasHost,
			OnCanvasHostLayout:     func() { d.runOnUI(func() {}) },
			CanvasPageFocus:        &d.pageFocus,
			CameraStatus:           d.cameraStatus,
			Arrange:                arrange,
			ArrangeEnabled:         arrangeEnabled,
			ArrangeStatus:          d.arrangeStatus,
			EditCanvasSelection:    selectionGeometry,
			SelectedCanvasEdges:    d.selectedCanvasEdges,
			CanvasCurveObserver:    func() func([]canvasDrawnCurve) { return d.canvasCurveObserver },
			Repositories:           d.recent,
			SelectRepository:       selectRepository,
			PickRepository:         d.pickWorkspaceRepository,
			RepoSwitcherOpen:       &d.repoSwitcherOpen,
			RepoSwitcherFocus:      &d.repoSwitcherFocus,
			RefreshRepoSwitcher:    refreshRepositorySwitcher,
			RepoWindowIsOpen: func(path string) bool {
				return d.repoWindowIsOpen != nil && d.repoWindowIsOpen(path)
			},
			WindowFocusNotice:      d.repositoryFocusNoticeOnUI(),
			OpenSettings:           d.repositorySettingsActionOnUI(),
			RepositoryActionsFocus: &d.repositoryActionsFocus,
			ImportMedia:            importMedia,
			ImportMediaAvailable:   func() bool { return !d.mediaPickerPending && d.mediaPickerReadyOnUI() },
			AssetFolder:            d.assetFolder,
			AssetFolderDrop:        d.assetFolderDropActionOnUI(),
			AssetFolderMoveNotice:  d.assetFolderMoveNoticeOnUI(),
			RevealAssetID:          d.assetFolderRevealFocusIDOnUI(),
			ChangeAssetFolder:      d.changeAssetFolderOnUI,
			NewAssetFolder:         d.newAssetFolderActionOnUI(),
			ShowAllAssets:          d.showAllAssetsOnUI,
			UpdateTrash:            updateTrash,
			BatchTrash:             d.assetListTrashActionOnUI(trashAction),
			PurgeTrash:             purgeTrash,
			RetryTrashCleanup:      retryTrashCleanup,
			AssetGallery:           d.assetGallery,
			SelectAllAssets:        func() { d.selectAllActiveSurfaceOnUI() },
			SetAssetGallery:        d.setAssetGalleryOnUI,
			AssetSearch:            d.assetSearch,
			AssetSearchMatches:     d.assetSearchMatcherOnUI(),
			AssetSearchFocus:       &d.assetSearchFocus,
			TakeAssetSearchFocus: func() bool {
				if !d.focusAssetSearch || d.assetFolder != nil {
					return false
				}
				d.focusAssetSearch = false
				return true
			},
			SetAssetSearch:     d.setAssetSearchOnUI,
			AssetViews:         d.assetSavedViewActionsOnUI(),
			GalleryOptions:     d.galleryOptions,
			SetGalleryOptions:  func(options assetGalleryOptions) { d.galleryOptions = options },
			AssetSort:          d.assetSort,
			AssetOrder:         d.assetOrder,
			AssetOrderStatus:   d.assetOrderStatus,
			AssetDetailsScroll: d.assetDetailsScroll,
			UndatedAssetCount:  d.undatedAssetCount,
			SetAssetSort:       d.assetSortActionOnUI(),
			NavigateAsset:      d.relationshipNavigationActionOnUI(),
			FilterNotice:       d.filterNotice,
		}
		if len(presentation) != 0 {
			p := presentation[0]
			actions.ReadShellNotice = p.notice.Get
			actions.RepositoryMenuOpen = p.repositoryMenu
			actions.RepositoryMenuReady = func() bool { return !p.surface.Get().loading }
			actions.OpenSettings = func() {
				d.runOnUI(func() { d.openWorkspaceSettingsOnUI(&d.repositoryActionsFocus) })
			}
			actions.ReadRepositories = p.recent.Get
			actions.ReadWindowFocusNotice = func() *repositoryFocusNotice {
				// The two cards share the bottom-right slot; prefer failures.
				if d.currentWorkspaceRevealNotice().visible() || p.notice.Get().canvasDetail.reason != "" {
					return nil
				}
				return p.windowNotice.Get()
			}
			actions.ReadAssetBrowse = p.browse.Get
			actions.ReadAssetDetails = p.details.Get
			actions.AssetFocused = func(id int64, row ui.Element) { p.focusedAssetID, p.focusedAsset = id, row }
			actions.RestoreAssetFocus = func() int64 { return p.restoreAssetID }
			actions.LightboxReturnRow = p.lightboxReturnRow.Get
			actions.ReadDrawerSelection = func() []int64 { return p.assetSelection.Get().drawer }
			actions.AssetsPoster = func(key canvasPosterKey) *ui.Bitmap {
				posters := p.posters.Get()
				if d.posterSource.assets.workspace != nil && d.posterScopeCurrentOnUI(d.posterSource) {
					if bitmap := posters.bitmaps[key]; bitmap != nil {
						return bitmap
					}
				}
				return d.retainedPosterOnUI(key)
			}
			actions.SetAssetGallery = desktopOnUI(d, d.setAssetGalleryOnUI)
			actions.SetAssetSearch = desktopOnUI(d, d.setAssetSearchOnUI)
			base := actions
			actions.RefreshAssetActions = func() workspaceActions {
				return d.currentAssetViewActions(base)
			}
		}
		workspaceView(d.workspace, d.page, d.selectedID, errorText, d.loading, actions,
			previewPane{Bitmap: d.previewBitmap, Status: d.previewStatus})
		d.renderWorkspaceActionFailure(presentation...)
	})
	d.focusCanvasDrawerOnUI()
	if d.restoreCanvasFocus && focusCanvas == d.focusCanvas {
		d.restoreCanvasFocus = false
		if d.canvasPointerScopeOnUI().workspace != nil {
			d.canvasHost.Focus()
		}
	}
	d.restoreAssetSearchFocusOnUI()
	if len(presentation) == 0 {
		d.renderCommandPalette()
	}
	if len(presentation) == 0 && d.settingsOpen {
		snapshot := d.desktopSettingsSnapshotOnUI()
		d.renderSettingsModal(func() *SettingsSnapshot { return &snapshot.data })
	}
	if len(presentation) == 0 {
		d.renderLightbox()
	}
	if len(presentation) == 0 {
		d.renderInspector(nil)
		d.renderTrashConfirmation()
	}
	if len(presentation) == 0 {
		d.renderAssetMenuCompression(d.assetDialogsPresentationOnUI)
		d.renderAssetFolderCreate(d.assetDialogsPresentationOnUI)
		d.renderAssetFolderRename(d.assetDialogsPresentationOnUI)
	}
	d.restoreAssetFolderFocusOnUI()
}

func (d *Desktop) switchRecentRepository(path string) {
	d.runOnUI(func() { d.switchRecentRepositoryOnUI(path) })
}

func (d *Desktop) switchRecentRepositoryOnUI(path string) {
	if d.closed || d.loading || d.owner == nil || d.dispatcher == nil || d.workspace == nil || path == "" || path == d.workspace.Repository.Path {
		return
	}
	if open := d.openRepositoryWindow; open != nil {
		d.repoSwitcherFocus.Focus()
		var name string
		for _, repository := range d.recent {
			if repository.Path == path {
				name = repository.Name
				break
			}
		}
		d.windowFocusRequest++
		request, session := d.windowFocusRequest, d.repositorySessionID
		if d.windowFocusNotice != nil {
			d.windowFocusNotice = nil
			d.deferUIEffect(d.dispatcher.Invalidate)
		}
		d.deferUIEffect(func() {
			err := open(path, func() {
				d.runOnUI(func() {
					if !d.closed && session == d.repositorySessionID && request == d.windowFocusRequest {
						d.showRepositoryFocusNoticeOnUI(name, session)
					}
				})
			})
			d.runOnUI(func() {
				if !d.closed && session == d.repositorySessionID && request == d.windowFocusRequest {
					const title = "Couldn’t open repository window"
					if err != nil {
						d.reportRepositoryActionFailureOnUI(title, err)
					} else {
						d.clearWorkspaceActionFailureOnUI(title)
					}
					d.deferUIEffect(d.dispatcher.Invalidate)
				}
			})
		})
		return
	}
	d.openRepositoryForSwitchOnUI(path)
}

func (d *Desktop) showWorkspaceActionFailureOnUI(title, reason string) {
	d.showScopedWorkspaceActionFailureOnUI(title, reason, "")
}

func (d *Desktop) showScopedWorkspaceActionFailureOnUI(title, reason, operation string) {
	notice := (revealErrorNotice{title: title, reason: reason, operation: operation, generation: d.generation}).newOccurrence()
	if d.revealNotice == nil {
		d.revealNotice = ui.NewSignal(notice)
		return
	}
	d.revealNotice.Set(notice)
}

func (d *Desktop) clearWorkspaceActionFailureOnUI(title string, operation ...string) {
	if d.revealNotice != nil {
		notice := d.revealNotice.Peek()
		if notice.generation == d.generation && notice.title == title &&
			(len(operation) == 0 || notice.operation == operation[0]) {
			d.revealNotice.Set(revealErrorNotice{})
		}
	}
}

func (d *Desktop) workspaceActionNoticeKey(event ui.KeyEvent) bool {
	if event.Key != ui.KeyEscape || event.Mods != 0 {
		return false
	}
	var dismissed bool
	d.runOnUI(func() { dismissed = d.dismissWorkspaceActionNoticeOnUI(false) })
	return dismissed
}

func (d *Desktop) renderWorkspaceActionFailure(presentation ...*desktopPresentation) {
	c := ui.Current()
	errorNotice(func() errorNoticeContent {
		settingsOpen, compressionOpen := d.settingsOpen, d.assetCompression != nil
		if len(presentation) != 0 {
			settingsOpen = presentation[0].settings.Get().open
			compressionOpen = presentation[0].assetDialogs.Get().compress != nil
		}
		if settingsOpen || compressionOpen {
			return errorNoticeContent{}
		}
		if notice := d.currentWorkspaceRevealNotice(); notice.visible() {
			return notice.content()
		}
		if len(presentation) != 0 {
			return presentation[0].notice.Get().canvasDetail
		}
		return d.visibleCanvasDetailNoticeOnUI()
	}, func() float32 { return c.Size().Get().Width },
		func() bool { return c.Theme().Dark }, false, func(restore bool) {
			d.runOnUI(func() { d.dismissWorkspaceActionNoticeOnUI(restore) })
		})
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
