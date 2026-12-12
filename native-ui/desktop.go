package nativeui

import (
	"context"
	"image"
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
	mediaPicker          mediaPicker
	mediaPickerPending   bool
	lightboxSavePicker   lightboxSavePicker
	lightboxSavePending  bool
	lightboxClipboard    lightboxClipboard
	repositories         *repoapp.Application
	dispatcher           uiDispatcher
	owner                *repositoryCommandOwner
	fileClipboard        fileClipboard
	clipboardStageDir    string
	clipboardCopyPending bool
	clipboardStaged      service.ClipboardCopy // Protected by stateMu until the UI or Close takes it.
	// workspaceLoader overrides the normal context-aware loader in focused tests.
	workspaceLoader              func(context.Context, repoapp.Repository) (*WorkspaceData, error)
	inspector                    *inspectorState
	promptLibraryList            func(string) ([]service.PromptInfo, error)
	promptLibrary                promptLibraryState
	recent                       []repoapp.Repository
	recentWarning                string
	workspace                    *WorkspaceData
	page                         workspacePage
	assetStatus                  assetStatusMode
	assetStatusVersion           uint64
	pairingFilter                assetPairingFilter
	availabilityFilter           assetAvailabilityFilter
	tagFilterKey                 int
	tagFilterCatalog             assetTagFilterCatalog
	assetTagFilterKey            int
	assetTagFilterCatalog        assetTagFilterCatalog
	savedAssetTag                *assetSavedTag
	selectedID                   int64
	selectedCanvasEdges          []int64
	selectedCanvasIDs            []int64
	selectedAssetIDs             []int64
	assetSelectionAnchor         int64
	canvasPointer                canvasPointerGesture
	canvasMarquee                *canvasMarqueeSelection
	canvasDrawers                canvasDrawerState
	focusCanvas                  bool
	restoreCanvasFocus           bool
	assetFolder                  *assetFolderView
	assetFolderMove              *assetFolderMoveState
	folderCreate                 *assetFolderCreate
	assetFolderFocus             *assetFolderView
	assetCompression             *assetCompressionDialog
	assetFolderRename            *assetFolderRenameDialog
	assetFolderReveal            *assetFolderReveal
	assetSort                    assetSortOrder
	assetOrder                   []int
	assetOrderStatus             assetStatusMode
	assetDetailsScroll           ui.ScrollState
	assetGallery                 bool
	assetSearch                  string
	assetSearchResults           *assetSearchResults
	assetSearchFocus             ui.Handle
	focusAssetSearch             bool
	galleryOptions               assetGalleryOptions
	assetViews                   assetSavedViewsState
	canvasRelScroll              ui.ScrollState
	canvasDismissedNotice        string
	undatedAssetCount            bool
	errorText                    string
	filterNotice                 string
	loading                      bool
	closed                       bool
	palette                      CommandPaletteState
	paletteContextRevision       uint64
	paletteRecentIDs             []string
	palettePendingCamera         map[uint64]string
	palettePendingArrange        map[uint64]string
	paletteAssetSearch           paletteAssetSearchState
	paletteAssetSearchLoad       paletteAssetSearchLoader
	paletteRescanPending         bool
	cacheInvalidating            bool
	paletteRescanError           string
	paletteRescanRequest         uint64
	paletteRescanCommandID       uint64
	paletteRescanCancel          context.CancelFunc
	paletteRescan                paletteRescanOperation
	rescanSettingsSeq            map[SettingKey]uint64 // Settled setting sequences when the active rescan started.
	palettePendingPromptRecent   bool
	paletteDismissedFromHeader   bool
	promptLibraryReturnToCommand bool
	appearance                   desktopAppearance
	sharedAppearance             *desktopAppearance
	shortcuts                    desktopShortcuts
	sharedShortcuts              *desktopShortcuts
	settingsShortcutRevision     uint64
	settingsOpen                 bool
	settingsSession              uint64
	settingsState                SettingsViewState
	settingsSnapshot             SettingsSnapshot
	settingsLoadID               uint64
	settingsSaving               map[SettingKey]uint64
	settingsSet                  func(string, string, string) error
	settingsGet                  func(string, string) (string, error)
	settingsQueueMu              sync.Mutex
	settingsQueue                []settingsQueueOperation
	settingsQueueRunning         bool
	settingsQueueSequence        uint64
	settingsShutdownErrors       map[uint64]error
	settingsWorkspaceSequence    map[SettingKey]uint64
	settingsReturnFocus          *ui.Handle
	settingsPaletteRecentID      string
	repositoryActionsFocus       ui.Handle
	pageFocus                    ui.Handle
	canvasHost                   ui.Handle
	canvasCardFocus              ui.Handle
	canvasEdgeFocus              canvasKeyboardEdgeFocus
	canvasConnect                canvasConnectState
	assetRowFocus                ui.Handle
	canvasContextMenu            *canvasContextMenu
	canvasCurveObserver          func([]canvasDrawnCurve)
	arrangeCommandID             uint64
	assetLifecycleCommandID      uint64
	trashConfirmation            *assetTrashConfirmation
	arrangeCommandPath           string
	arrangeCommandGen            uint64
	arrangeStatus                string
	arrangeCommit                arrangeGeometryCommit // Optional pre-commit test hook; it does not replace the atomic write.
	arrangeCalculate             arrangeInputCalculator
	arrangeReload                func(string) (*service.CanvasData, error)
	viewLayoutWidthSet           func(string, float64) error // Optional pre-commit test hook; the atomic write remains authoritative.
	modeCommandID                uint64
	modeCommandPath              string
	modeCommandGen               uint64
	modeTarget                   string
	modeCommandRetry             bool
	modeRetry                    modeGeometryRetryState
	modeStatus                   string
	modeReconciliationRequired   bool
	modeCommit                   arrangeGeometryCommit              // Optional pre-commit test hook; it does not replace the atomic write.
	modeSettingsSet              func(string, string, string) error // Optional pre-commit test hook; the atomic write remains authoritative.
	modeReload                   func(string) (*service.CanvasData, string, service.Viewport, bool, error)
	cameraIntentSequence         uint64
	pendingCanvasFit             canvasFitKey
	canvasFitFocusReady          bool
	modeLayoutCalculate          modeLayoutCalculator
	commandButtonFocus           ui.Handle
	paletteFromHeader            bool
	openRepositoryWindow         func(string, func()) error
	windowFocusRequest           uint64
	windowFocusNotice            *repositoryFocusNotice
	repoWindowIsOpen             func(string) bool
	repoSwitcherOpen             bool
	repoSwitcherFocus            ui.Handle
	repoSwitcherRefresh          uint64
	claimRepositoryWindow        func(context.Context, string) (bool, error)
	repositoryWindowChanged      func(repoapp.Repository)
	generation                   uint64
	repositorySessionID          uint64 // Advances when the mounted repository changes, not on failed navigation.
	cancel                       context.CancelFunc
	activeID                     uint64
	cameraCommandID              uint64
	cameraCommandPath            string
	cameraStatus                 string
	shutdownDone                 <-chan struct{}
	shutdownReady                chan struct{}
	noOwnerWork                  sync.WaitGroup
	noOwnerWorkPending           int
	noOwnerWorkDone              <-chan struct{}
	lightbox                     *lightboxState
	lightboxInfoOpen             bool
	lightboxPreview              *desktopPreview
	preview                      *desktopPreview
	previewBitmap                *ui.Bitmap
	previewPixels                *image.RGBA
	previewStatus                previewViewState
	posterSource                 posterScope
	canvasPosterDemand           canvasAndDrawerPosterDemand
	canvasPosterBitmaps          map[canvasPosterKey]*ui.Bitmap
	canvasPosterPromotions       map[canvasPosterKey]*canvasPosterPromotion
	canvasPosterRequest          canvasPosterProjection
	stateMu                      sync.Mutex
	uiMu                         sync.Mutex
	uiEffects                    []func()
	operationMu                  sync.Mutex
	noticeMu                     sync.Mutex
	noticeQueued                 bool
	pendingNotice                func()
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
	d.lightboxSavePicker = windowLightboxSavePicker(window)
	d.lightboxClipboard.writePNG = writeLightboxPNG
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

func (d *Desktop) View(c *ui.Context) {
	d.runOnUI(func() { d.viewOnUI(c, nativeQuestionMark) })
}

// viewOnUI and every inline Clicked callback it invokes share the outer UI
// boundary. Nested callbacks use direct methods and do not reacquire uiMu.
func (d *Desktop) viewOnUI(c *ui.Context, questionMark func() bool) {
	d.applyAppearanceOnUI(c)
	d.syncCanvasDrawersOnUI(c)
	d.dismissStaleCanvasContextMenuOnUI(c)
	d.installWorkspaceSettingsShortcut(c)
	d.onCustomizableShortcut(c, "show-commands", func() {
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
	d.onCustomizableShortcut(c, "toggle-assets", func() {
		d.runOnUI(func() {
			if !d.competingTrashModalOnUI() && d.trashConfirmation == nil && d.canvasContextMenu == nil {
				d.setCanvasDrawerOpenOnUI(c, false, !d.canvasDrawers.assetsOpen)
			}
		})
	})
	connectActive := d.installCanvasConnectShortcuts(c)
	if !connectActive && d.canCloseTemporaryCanvasDrawerOnUI() && !d.competingTrashModalOnUI() && d.trashConfirmation == nil && d.canvasContextMenu == nil {
		c.OnWindowShortcut(0, ui.KeyEscape, func() {
			d.runOnUI(func() {
				if !d.competingTrashModalOnUI() && d.trashConfirmation == nil && d.canvasContextMenu == nil {
					d.closeTemporaryCanvasDrawerOnUI(c)
				}
			})
		})
	}
	d.onCustomizableShortcut(c, "toggle-inspector", func() {
		d.runOnUI(func() {
			if d.folderCreate != nil || d.palette.Open || d.settingsOpen || d.promptLibrary.open || d.trashConfirmation != nil {
				return
			}

			if d.inspectorModalOnUI() && (!d.inspector.busy || len(d.inspector.records) == 0) {
				d.closeInspectorOnUI()
				return
			}
			if d.canvasDrawersAvailableOnUI() {
				d.setCanvasDrawerOpenOnUI(c, true, !d.canvasDrawers.inspectorOpen)
			} else {
				d.openInspectorOnUI(d.inspectorScopeOnUI(), "")
			}
		})
	})
	// GTK can report Shift+Slash for a layout's literal slash. The default
	// help shortcut uses the layout's actual symbol when it is available.
	helpShortcut, _ := d.effectiveShortcut("show-shortcuts")
	if questionMark == nil || helpShortcut != customizableShortcuts["show-shortcuts"] {
		d.onCustomizableShortcut(c, "show-shortcuts", func() {
			d.runOnUI(d.openKeyboardSettingsOnUI)
		})
	}
	d.onCustomizableShortcut(c, "auto-arrange-active", func() {
		d.runOnUI(func() {
			if d.page == canvasPage && d.canOpenWorkspaceSettingsOnUI() {
				d.runPaletteActionOnUI("auto-arrange-active", c)
			}
		})
	})
	d.installAssetTrashShortcut(c)
	if !d.competingTrashModalOnUI() && d.trashConfirmation == nil && len(d.trashTargetsOnUI(purgeAssetsAction)) != 0 {
		for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
			c.OnWindowShortcut(ui.Shift, key, func() {
				d.runOnUI(func() { d.requestTrashActionOnUI(purgeAssetsAction) })
			})
		}
	}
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
			OpenFolder: d.openFolderOnUI,
			CreateRepo: d.createRepoOnUI,
			SelectRepo: d.openRepositoryOnUI,
		}
		ui.Box(c).Fill().Focusable().Label("Recent repositories").Bind(&d.pageFocus).Children(func() {
			landingState(d.recent, actions, errorText, d.loading)(c)
		})
		d.renderCommandPalette(c)
		d.renderSettingsModal(c)
		return
	}
	d.installRepositoryHistoryShortcuts(c)
	d.runPendingCanvasFitOnUI(c)
	d.installCanvasViewShortcuts(c)
	if !connectActive && !d.canCloseTemporaryCanvasDrawerOnUI() {
		d.installCanvasClearSelectionShortcut(c)
	}
	d.installAssetLayoutShortcuts(c)
	var selectionGeometry func(string)
	if d.canvasSelectionGeometryReadyOnUI() {
		selectionGeometry = func(action string) { d.canvasSelectionGeometryOnUI(c, action) }
	}
	d.ensurePreviewBitmap()
	var importMedia func()
	if !d.mediaPickerPending && d.mediaPickerReadyOnUI() {
		importMedia = d.importMediaOnUI
	}
	d.registerFileClipboardShortcuts(c)
	var selectRepository func(string)
	var refreshRepositorySwitcher func()
	var openCommandPalette func()
	if !d.closed && !d.loading && d.owner != nil && d.dispatcher != nil {
		selectRepository = d.switchRecentRepositoryOnUI
		refreshRepositorySwitcher = d.refreshRepoSwitcherOnUI
		openCommandPalette = func() {
			d.paletteFromHeader = true
			d.openCommandPaletteOnUI()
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
	canvasPointer, observeCanvasPointer := d.canvasPointerInputOnUI(c)
	canvasNudge, canvasNudgeMarquee := d.canvasNudgeActionOnUI(c)
	clearAssetFilters := d.clearAssetFiltersActionOnUI()
	assetTagCatalog := d.currentAssetTagCatalog()
	assetTagKey := d.currentAssetTagKey()
	arrangeEnabled := d.canArrangeOnUI(c) && d.paletteCanvasHasItems()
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
	var fitSelection func()
	if _, ok := d.fitSelectionViewportOnUI(c); ok {
		fitSelection = func() { d.fitSelectionOnUI(c) }
	}
	var toggleFocusCanvas func()
	if d.canToggleFocusCanvasOnUI() {
		toggleFocusCanvas = func() { d.toggleFocusCanvasOnUI() }
	}
	var reloadCanvas func()
	if d.canReloadCanvasModeOnUI() {
		reloadCanvas = d.reloadCanvasModeOnUI
	}
	focusCanvas := d.focusCanvas
	page := ui.Box(c)
	if canvasFitsByPosition {
		// Do not reuse the landing page's mount and focus state.
		page.Key("workspace-page")
	}
	page.Fill().Focusable().Label("Workspace page").Bind(&d.pageFocus)
	if canvasFitsByPosition && d.canUseCanvasViewShortcutsOnUI(c) {
		// GTK raw keys reach the workspace's focus chain, not a window shortcut.
		page.AutoFocus()
	}
	page.ObserveInput(func(event ui.InputEvent) {
		if observeCanvasPointer != nil {
			observeCanvasPointer(event)
		}
		d.observeKeyboardHelp(c, event, questionMark)
		d.observeCanvasFitKeys(event)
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
		workspaceView(c, d.workspace, d.page, d.selectedID, errorText, d.loading, workspaceActions{
			Back:                   d.backToRecentOnUI,
			OpenCommandPalette:     openCommandPalette,
			CanvasAction:           func(id string) { d.runPaletteActionOnUI(id, c) },
			CanvasShortcut:         d.canvasControlShortcut,
			CanvasDismissedNotice:  &d.canvasDismissedNotice,
			CanvasCanReset:         d.canNavigateCanvasCameraOnUI(c),
			CanvasCanConnect:       d.canEditCanvasRelationshipsOnUI(d.canvasPointerScopeOnUI()),
			CanvasConnectAction:    func(tool canvasConnectTool) { d.startCanvasConnectOnUI(c, tool) },
			CanvasAssetsOpen:       d.canvasDrawers.assetsVisible,
			CanvasInspectorOpen:    d.canvasDrawers.inspectorVisible || d.inspectorModalOnUI(),
			AssetsOwnSelection:     d.inspectorUsesAssetsSelectionOnUI(),
			CommandPaletteFocus:    &d.commandButtonFocus,
			SetPage:                d.changePageOnUI,
			SelectAsset:            selectAsset,
			ClickAssetListRow:      d.clickAssetListRowActionOnUI(),
			AssetRowDrag:           d.bindAssetFolderDragOnUI,
			AssetRowMenu:           d.assetRowMenuOnUI,
			SelectedAssetIDs:       d.selectedAssetIDs,
			OpenLightbox:           d.lightboxOpenActionOnUI(),
			OpenInspector:          d.inspectorActionOnUI(),
			SetCanvasPosters:       d.setDrawnCanvasPosters,
			SetAssetsPosters:       d.assetsPosterDemandActionOnUI(),
			AssetsPoster:           d.assetPosterOnUI,
			CanvasPoster:           d.canvasPosterOnUI,
			CanvasPromotedPoster:   d.canvasPosterForDraw,
			SelectedCanvasIDs:      d.selectedCanvasIDs,
			CanvasPointer:          canvasPointer,
			RenderCanvasMenu:       d.renderCanvasContextMenu,
			RenderCanvasEdgeKeys:   d.renderCanvasEdgeKeyboardOnUI,
			RenderCanvasConnect:    d.renderCanvasConnectTools,
			CanvasConnect:          d.canvasConnect.tool,
			Drawers:                d.canvasDrawerActionsOnUI(),
			CanvasDrop:             d.canvasExternalDropActionOnUI(),
			WorkspaceGeneration:    d.generation,
			CanvasCardFocus:        &d.canvasCardFocus,
			AssetRowFocus:          &d.assetRowFocus,
			CanvasGesture:          d.canvasPointer,
			CanvasNudge:            canvasNudge,
			CanvasNudgeMarquee:     canvasNudgeMarquee,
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
			ModeStatus:             d.modeStatus,
			ReconciliationRequired: d.modeReconciliationRequired,
			ReloadCanvas:           reloadCanvas,
			Fit:                    fitCamera,
			FitSelection:           fitSelection,
			FocusCanvas:            focusCanvas && !d.repoSwitcherOpen,
			ToggleFocusCanvas:      toggleFocusCanvas,
			CanvasInteractive:      !d.modeReconciliationRequired,
			CanvasHost:             &d.canvasHost,
			CameraStatus:           d.cameraStatus,
			Arrange:                arrange,
			ArrangeEnabled:         arrangeEnabled,
			ArrangeStatus:          d.arrangeStatus,
			EditCanvasSelection:    selectionGeometry,
			SelectedCanvasEdges:    d.selectedCanvasEdges,
			ObserveCanvasCurves:    d.canvasCurveObserver,
			Repositories:           d.recent,
			SelectRepository:       selectRepository,
			RepoSwitcherOpen:       &d.repoSwitcherOpen,
			RepoSwitcherFocus:      &d.repoSwitcherFocus,
			RefreshRepoSwitcher:    refreshRepositorySwitcher,
			RepoWindowIsOpen:       d.repoWindowIsOpen,
			WindowFocusNotice:      d.repositoryFocusNoticeOnUI(),
			OpenPromptLibrary:      openPromptLibrary,
			OpenSettings:           d.repositorySettingsActionOnUI(),
			RepositoryActionsFocus: &d.repositoryActionsFocus,
			ImportMedia:            importMedia,
			AssetFolder:            d.assetFolder,
			AssetFolderDrop:        d.assetFolderDropActionOnUI(c.Theme()),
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
			SelectAllAssets:        func() { d.selectAllActiveSurfaceOnUI(c) },
			SetAssetGallery:        d.setAssetGalleryOnUI,
			AssetSearch:            d.assetSearch,
			AssetSearchMatches:     d.assetSearchMatcherOnUI(),
			AssetSearchFocus:       &d.assetSearchFocus,
			SetAssetSearch:         d.setAssetSearchOnUI,
			AssetViews:             d.assetSavedViewActionsOnUI(),
			GalleryOptions:         d.galleryOptions,
			SetGalleryOptions:      func(options assetGalleryOptions) { d.galleryOptions = options },
			AssetSort:              d.assetSort,
			AssetOrder:             d.assetOrder,
			AssetOrderStatus:       d.assetOrderStatus,
			AssetDetailsScroll:     &d.assetDetailsScroll,
			UndatedAssetCount:      d.undatedAssetCount,
			SetAssetSort:           d.assetSortActionOnUI(),
			NavigateAsset:          d.relationshipNavigationActionOnUI(),
			FilterNotice:           d.filterNotice,
		}, previewPane{Bitmap: d.previewBitmap, Status: d.previewStatus})
	})
	d.focusCanvasDrawerOnUI(c)
	if d.restoreCanvasFocus && focusCanvas == d.focusCanvas {
		d.restoreCanvasFocus = false
		if d.canvasPointerScopeOnUI().workspace != nil {
			d.canvasHost.Focus(c)
		}
	}
	if d.focusAssetSearch && (d.page == assetsPage || d.drawerAssetsVisibleOnUI()) && d.assetFolder == nil {
		d.focusAssetSearch = false
		d.assetSearchFocus.Focus(c)
	}
	d.renderCommandPalette(c)
	d.renderPromptLibrary(c)
	d.renderSettingsModal(c)
	d.renderLightbox(c)
	d.renderInspector(c)
	d.renderTrashConfirmation(c)
	d.renderAssetMenuCompression(c)
	d.renderAssetFolderCreate(c)
	d.restoreAssetFolderFocusOnUI(c)
	d.renderAssetFolderRename(c)
}

func (d *Desktop) switchRecentRepository(path string) {
	d.runOnUI(func() { d.switchRecentRepositoryOnUI(path) })
}

func (d *Desktop) switchRecentRepositoryOnUI(path string) {
	if d.closed || d.loading || d.owner == nil || d.dispatcher == nil || d.workspace == nil || path == "" || path == d.workspace.Repository.Path {
		return
	}
	if open := d.openRepositoryWindow; open != nil {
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
				if !d.closed && (err != nil || d.errorText == "Workspace error: "+errRepositoryWindowClosing.Error()) {
					d.setError(err)
					d.deferUIEffect(d.dispatcher.Invalidate)
				}
			})
		})
		return
	}
	d.openRepositoryForSwitchOnUI(path)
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
