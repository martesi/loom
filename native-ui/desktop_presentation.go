package nativeui

import (
	"maps"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/repoconfig"
)

type desktopAssetSelection struct {
	main, drawer, canvas []int64
	primary              int64
}

func (d *Desktop) desktopAssetSelectionOnUI() desktopAssetSelection {
	return desktopAssetSelection{
		main: slices.Clone(d.selectedAssetIDs), drawer: slices.Clone(d.canvasDrawers.assetsSelection),
		canvas: slices.Clone(d.selectedCanvasIDs), primary: d.selectedID,
	}
}

type desktopSurface struct {
	workspace   *WorkspaceData
	page        workspacePage
	loading     bool
	mode        string
	modeCommand uint64
	reconcile   bool
	shortcuts   uint64
}

type desktopLanding struct {
	recent  []repoapp.Repository
	error   string
	loading bool
}

func sameCanvasFrame(a, b canvasFrameState) bool {
	// Equal metadata does not make a replacement snapshot equivalent: a
	// geometry command can clear a temporary pose at the existing saved X/Y.
	return a.canvas == b.canvas && reflect.DeepEqual(a, b)
}

func sameDesktopLanding(a, b desktopLanding) bool {
	return a.error == b.error && a.loading == b.loading && slices.Equal(a.recent, b.recent)
}

type desktopPosters struct {
	revision uint64
	bitmaps  map[canvasPosterKey]*ui.Bitmap
}

type desktopInspectorSnapshot struct {
	relationRevision uint64
	owner            *inspectorState
	records          []inspectorRecord
	edges            []int64
	assetCount       int
	docked           bool
	busy             bool
	confirm          bool
	mixed            bool
	message          string
	focus            string
	move             *inspectorMoveRequest
	moveReady        bool
	arranging        bool
	attachment       bool
}

func (d *Desktop) desktopInspectorSnapshotOnUI() desktopInspectorSnapshot {
	snapshot := desktopInspectorSnapshot{owner: d.inspector, arranging: d.arrangeCommandID != 0}
	if d.canvasDrawers.inspectorVisible {
		snapshot.relationRevision = d.paletteContextRevision
	}
	if d.inspectorUsesAssetsSelectionOnUI() {
		snapshot.assetCount = len(d.canvasDrawers.assetsSelection)
	} else {
		snapshot.edges = slices.Clone(d.selectedCanvasEdges)
	}
	if owner := snapshot.owner; owner != nil {
		snapshot.docked = owner.docked
		snapshot.records = slices.Clone(owner.records)
		snapshot.busy, snapshot.confirm, snapshot.mixed = owner.busy, owner.confirm, owner.mixed
		snapshot.message, snapshot.focus, snapshot.move = owner.message, owner.focusTarget, owner.move
		snapshot.moveReady = owner.move != nil && owner.move.ready
		snapshot.attachment = d.promptLibrary.open && d.promptLibrary.attachment == owner
	}
	return snapshot
}

type desktopSettingsSnapshot struct {
	open bool
	data SettingsSnapshot
}

func (d *Desktop) desktopSettingsSnapshotOnUI() desktopSettingsSnapshot {
	if !d.settingsOpen {
		return desktopSettingsSnapshot{}
	}
	state := d.shortcutState()
	if d.settingsShortcutRevision != state.revision {
		d.settingsShortcutRevision = state.revision
		d.settingsSnapshot.Shortcuts = d.settingsShortcutsFromCatalog()
	}
	d.syncAppearanceSettingsOnUI()
	snapshot := d.settingsSnapshot
	snapshot.Availability = maps.Clone(snapshot.Availability)
	snapshot.Shortcuts = slices.Clone(snapshot.Shortcuts)
	snapshot.ShortcutFeedback = state.feedback
	snapshot.RebindingUnavailable = state.loadErr || state.saving
	switch {
	case d.cacheInvalidating:
		snapshot.BusyOperation = "invalidate"
	case d.paletteRescanPending:
		snapshot.BusyOperation = "rescan"
	}
	if d.paletteRescanError != "" {
		snapshot.Feedback = "Repository rescan failed: " + d.paletteRescanError
	}
	return desktopSettingsSnapshot{open: true, data: snapshot}
}

type desktopPromptSnapshot struct {
	session    uint64
	data       PromptLibraryData
	draft      *promptCreateDraft
	saving     bool
	draftError string
}

func (d *Desktop) desktopPromptSnapshotOnUI() desktopPromptSnapshot {
	state := &d.promptLibrary
	if !state.open {
		return desktopPromptSnapshot{}
	}
	snapshot := desktopPromptSnapshot{
		session: state.session, draft: state.createDraft, saving: state.attachment != nil && state.attachment.busy,
		data: PromptLibraryData{Items: slices.Clone(state.items), Query: state.query, SelectedID: state.selectedID,
			Loading: state.loading, Error: state.errorText, AutoFocusSearch: true},
	}
	if state.createDraft != nil {
		snapshot.draftError = state.createDraft.errorText
	}
	return snapshot
}

type desktopShellNotice struct {
	errorText, camera, arrange, mode string
}

func (d *Desktop) desktopShellNoticeOnUI() desktopShellNotice {
	return desktopShellNotice{d.displayErrorText(), d.cameraStatus, d.arrangeStatus, d.modeStatus}
}

type desktopPaletteSnapshot struct {
	open, loading            bool
	owner, request, sequence uint64
	resultCount              int
	assetError, notice       string
}

func (d *Desktop) desktopPaletteSnapshotOnUI() desktopPaletteSnapshot {
	if !d.palette.Open {
		return desktopPaletteSnapshot{}
	}
	search := &d.paletteAssetSearch
	return desktopPaletteSnapshot{open: true, loading: search.loading, owner: d.paletteContextRevision, sequence: d.paletteOpenSequence,
		request: search.requestID, resultCount: search.total, assetError: search.errorText, notice: d.paletteNotice()}
}

// Route changes unmount the old page. Landing updates keep the window and its
// shortcuts mounted. Canvas gestures and viewport changes keep their own host.
type desktopPresentation struct {
	context          *ui.Context
	surface          *ui.Signal[desktopSurface]
	landing          *ui.Signal[desktopLanding]
	lastSurface      desktopSurface
	lastLanding      desktopLanding
	posters          *ui.Signal[desktopPosters]
	lastPosters      uint64
	canvas           *ui.Signal[canvasFrameState]
	lastCanvas       canvasFrameState
	lightbox         *ui.Signal[*lightboxState]
	lastLightbox     *lightboxState
	drawers          *ui.Signal[canvasDrawerView]
	lastDrawers      canvasDrawerView
	palette          *ui.Signal[desktopPaletteSnapshot]
	lastPalette      desktopPaletteSnapshot
	contextMenu      *ui.Signal[*canvasContextMenu]
	lastContextMenu  *canvasContextMenu
	trash            *ui.Signal[*assetTrashConfirmation]
	lastTrash        *assetTrashConfirmation
	inspector        *ui.Signal[*desktopInspectorSnapshot]
	lastInspector    *desktopInspectorSnapshot
	assetSelection   *ui.Signal[desktopAssetSelection]
	lastAssets       desktopAssetSelection
	settings         *ui.Signal[*desktopSettingsSnapshot]
	lastSettings     *desktopSettingsSnapshot
	appearance       *ui.Signal[repoconfig.Appearance]
	lastAppearance   repoconfig.Appearance
	prompts          *ui.Signal[*desktopPromptSnapshot]
	lastPrompts      *desktopPromptSnapshot
	browse           *ui.Signal[*assetBrowsePresentation]
	lastBrowse       *assetBrowsePresentation
	details          *ui.Signal[assetDetailsPresentation]
	lastDetails      assetDetailsPresentation
	notice           *ui.Signal[desktopShellNotice]
	lastNotice       desktopShellNotice
	assetDialogs     *ui.Signal[assetDialogsPresentation]
	lastDialogs      assetDialogsPresentation
	repositoryMenu   *ui.Signal[bool]
	lastRepoMenu     bool
	recent           *ui.Signal[[]repoapp.Repository]
	lastRecent       []repoapp.Repository
	windowNotice     *ui.Signal[*repositoryFocusNotice]
	lastWindowNotice *repositoryFocusNotice
	focusedAsset     ui.Element
	focusedAssetID   int64
	restoreAssetID   int64
}

func (d *Desktop) desktopLandingOnUI() desktopLanding {
	return desktopLanding{slices.Clone(d.recent), d.displayErrorText(), d.loading}
}

func (d *Desktop) viewPresentation(questionMark func() bool) {
	c := ui.Current()
	var p *desktopPresentation
	d.runOnUI(func() {
		initial := d.desktopSurfaceOnUI()
		landing := d.desktopLandingOnUI()
		canvas := d.canvasFrameOnUI()
		drawers := d.canvasDrawerViewOnUI()
		palette := d.desktopPaletteSnapshotOnUI()
		inspector := d.desktopInspectorSnapshotOnUI()
		assets := d.desktopAssetSelectionOnUI()
		settings := d.desktopSettingsSnapshotOnUI()
		appearance := d.appearanceState().values
		prompts := d.desktopPromptSnapshotOnUI()
		browse, details := d.assetBrowsePresentationOnUI(), d.assetDetailsPresentationOnUI()
		notice := d.desktopShellNoticeOnUI()
		dialogs := d.assetDialogsPresentationOnUI()
		recent := slices.Clone(d.recent)
		windowNotice := d.repositoryFocusNoticeOnUI()
		p = &desktopPresentation{
			context: c, surface: ui.NewSignal(initial), lastSurface: initial,
			landing: ui.NewSignalFunc(landing, sameDesktopLanding), lastLanding: landing,
			posters: ui.NewSignalFunc(desktopPosters{d.canvasPosterRevision, maps.Clone(d.canvasPosterBitmaps)},
				func(a, b desktopPosters) bool { return a.revision == b.revision }),
			lastPosters: d.canvasPosterRevision,
			canvas:      ui.NewSignalFunc(canvas, sameCanvasFrame), lastCanvas: canvas,
			lightbox: ui.NewSignal(d.lightbox), lastLightbox: d.lightbox,
			drawers: ui.NewSignal(drawers), lastDrawers: drawers,
			palette: ui.NewSignal(palette), lastPalette: palette,
			contextMenu: ui.NewSignal(d.canvasContextMenu), lastContextMenu: d.canvasContextMenu,
			trash: ui.NewSignal(d.trashConfirmation), lastTrash: d.trashConfirmation,
			inspector: ui.NewSignal(&inspector), lastInspector: &inspector,
			assetSelection: ui.NewSignalFunc(assets, func(a, b desktopAssetSelection) bool { return reflect.DeepEqual(a, b) }),
			lastAssets:     assets,
			settings:       ui.NewSignal(&settings), lastSettings: &settings,
			appearance: ui.NewSignal(appearance), lastAppearance: appearance,
			prompts: ui.NewSignal(&prompts), lastPrompts: &prompts,
			browse: ui.NewSignal(&browse), lastBrowse: &browse,
			details: ui.NewSignal(details), lastDetails: details,
			notice: ui.NewSignal(notice), lastNotice: notice,
			assetDialogs: ui.NewSignal(dialogs), lastDialogs: dialogs,
			repositoryMenu: ui.NewSignal(d.repoSwitcherOpen), lastRepoMenu: d.repoSwitcherOpen,
			recent: ui.NewSignalFunc(recent, slices.Equal), lastRecent: recent,
			windowNotice: ui.NewSignal(windowNotice), lastWindowNotice: windowNotice,
		}
		if d.presentations == nil {
			d.presentations = make(map[*desktopPresentation]struct{})
		}
		d.presentations[p] = struct{}{}
		if d.assetDetailsScroll == nil {
			d.assetDetailsScroll, d.canvasRelScroll = ui.NewScrollState(), ui.NewScrollState()
		}
	})
	ui.OnCleanup(func() {
		d.runOnUI(func() { delete(d.presentations, p) })
	})
	ui.Watch(func() bool { return c.Size().Get().Width <= canvasDrawerCompactViewport }, func(compact, _ bool) {
		d.runOnUI(func() { d.canvasDrawers.compact = compact })
	})
	ui.Effect(func() { applyDesktopAppearance(c, p.appearance.Get()) })
	ui.Watch(p.repositoryMenu.Get, func(open, _ bool) {
		d.runOnUI(func() {
			if d.repoSwitcherOpen != open {
				d.repoSwitcherOpen = open
				if open {
					d.refreshRepoSwitcherOnUI()
				}
			}
		})
	})
	ui.DynamicOn(p.surface.Get, func(surface desktopSurface) {
		d.runOnUI(func() { d.viewOnUI(questionMark, p) })
	})
	ui.DynamicOn(p.lightbox.Get, func(lightbox *lightboxState) {
		if lightbox != nil {
			d.runOnUI(d.renderLightbox)
		}
	})
	ui.DynamicOn(func() uint64 {
		palette := p.palette.Get()
		if !palette.open {
			return 0
		}
		return palette.sequence + 1
	}, func(sequence uint64) {
		if sequence != 0 {
			commandPalette(&d.palette, func(query string) (CommandPaletteData, CommandPaletteActions) {
				p.palette.Get()
				var data CommandPaletteData
				var actions CommandPaletteActions
				d.runOnUI(func() { data, actions = d.commandPaletteSourceOnUI(query) })
				return data, actions
			}, d.runOnUI)
		}
	})
	ui.DynamicOn(func() *inspectorState {
		snapshot := p.inspector.Get()
		if snapshot.attachment || snapshot.owner == nil || snapshot.docked {
			return nil
		}
		return snapshot.owner
	}, func(owner *inspectorState) {
		if owner != nil {
			d.runOnUI(func() { d.renderInspector(p.inspector.Get) })
		}
	})
	ui.Show(func() bool { return p.settings.Get().open }, func() {
		d.runOnUI(func() {
			d.renderSettingsModal(func() *SettingsSnapshot { return &p.settings.Get().data })
		})
	})
	ui.DynamicOn(func() uint64 { return p.prompts.Get().session }, func(session uint64) {
		if session != 0 {
			d.runOnUI(func() { d.renderPromptLibrary(p.prompts.Get) })
		}
	})
	ui.DynamicOn(func() *assetFolderCreate { return p.assetDialogs.Get().create }, func(owner *assetFolderCreate) {
		if owner != nil {
			d.runOnUI(func() { d.renderAssetFolderCreate(p.assetDialogs.Get) })
		}
	})
	ui.DynamicOn(func() *assetFolderRenameDialog { return p.assetDialogs.Get().rename }, func(owner *assetFolderRenameDialog) {
		if owner != nil {
			d.runOnUI(func() { d.renderAssetFolderRename(p.assetDialogs.Get) })
		}
	})
	ui.DynamicOn(func() *assetCompressionDialog { return p.assetDialogs.Get().compress }, func(owner *assetCompressionDialog) {
		if owner != nil {
			d.runOnUI(func() { d.renderAssetMenuCompression(p.assetDialogs.Get) })
		}
	})
	ui.DynamicOn(p.trash.Get, func(dialog *assetTrashConfirmation) {
		if dialog != nil {
			d.runOnUI(d.renderTrashConfirmation)
		}
	})
}

func (d *Desktop) desktopSurfaceOnUI() desktopSurface {
	surface := desktopSurface{workspace: d.workspace, page: d.page, loading: d.loading,
		modeCommand: d.modeCommandID, reconcile: d.modeReconciliationRequired,
		shortcuts: d.shortcutState().revision}
	if d.workspace != nil {
		surface.mode = d.workspace.Mode
	}
	return surface
}

// Queue only changed projections. Post flushes reactive callbacks after uiMu
// has been released, including when the dispatch began off the window thread.
func (d *Desktop) publishDesktopPresentationOnUI() {
	if len(d.presentations) == 0 {
		return
	}
	surface := d.desktopSurfaceOnUI()
	canvas := d.canvasFrameOnUI()
	drawers := d.canvasDrawerViewOnUI()
	palette := d.desktopPaletteSnapshotOnUI()
	inspector := d.desktopInspectorSnapshotOnUI()
	assets := d.desktopAssetSelectionOnUI()
	settings := d.desktopSettingsSnapshotOnUI()
	appearance := d.appearanceState().values
	prompts := d.desktopPromptSnapshotOnUI()
	browse, details := d.assetBrowsePresentationOnUI(), d.assetDetailsPresentationOnUI()
	notice := d.desktopShellNoticeOnUI()
	dialogs := d.assetDialogsPresentationOnUI()
	recent := slices.Clone(d.recent)
	repositoryMenu := d.repoSwitcherOpen
	windowNotice := d.repositoryFocusNoticeOnUI()
	for p := range d.presentations {
		landing := p.lastLanding
		if surface.workspace == nil {
			landing = d.desktopLandingOnUI()
		}
		postersChanged := p.lastPosters != d.canvasPosterRevision
		inspectorChanged := p.lastInspector.owner != inspector.owner || !reflect.DeepEqual(*p.lastInspector, inspector)
		assetsChanged := !reflect.DeepEqual(assets, p.lastAssets)
		settingsChanged := !reflect.DeepEqual(settings, *p.lastSettings)
		appearanceChanged := appearance != p.lastAppearance
		promptsChanged := !reflect.DeepEqual(prompts, *p.lastPrompts)
		browseChanged := !reflect.DeepEqual(browse, *p.lastBrowse)
		detailsChanged := details != p.lastDetails
		repositoryMenuChanged := repositoryMenu != p.lastRepoMenu
		if surface == p.lastSurface && sameDesktopLanding(landing, p.lastLanding) && !postersChanged && sameCanvasFrame(canvas, p.lastCanvas) && d.lightbox == p.lastLightbox && drawers == p.lastDrawers && palette == p.lastPalette && p.lastContextMenu == d.canvasContextMenu && d.trashConfirmation == p.lastTrash && !inspectorChanged && !assetsChanged && !settingsChanged && !appearanceChanged && !promptsChanged && !browseChanged && !detailsChanged && notice == p.lastNotice && dialogs == p.lastDialogs && !repositoryMenuChanged && slices.Equal(recent, p.lastRecent) && windowNotice == p.lastWindowNotice {
			continue
		}
		p.lastSurface, p.lastLanding, p.lastCanvas = surface, landing, canvas
		p.lastLightbox = d.lightbox
		p.lastAssets = assets
		p.lastAppearance = appearance
		p.lastDetails = details
		p.lastNotice = notice
		p.lastDialogs = dialogs
		p.lastRepoMenu, p.lastRecent, p.lastWindowNotice = repositoryMenu, recent, windowNotice
		if browseChanged {
			p.lastBrowse = &browse
		}
		if promptsChanged {
			p.lastPrompts = &prompts
		}
		if settingsChanged {
			p.lastSettings = &settings
		}
		p.lastDrawers = drawers
		p.lastPalette = palette
		p.lastContextMenu = d.canvasContextMenu
		contextMenu := p.lastContextMenu
		p.lastTrash = d.trashConfirmation
		trash := p.lastTrash
		lightbox := p.lastLightbox
		if inspectorChanged {
			p.lastInspector = &inspector
		}
		var posters desktopPosters
		if postersChanged {
			p.lastPosters = d.canvasPosterRevision
			posters = desktopPosters{d.canvasPosterRevision, maps.Clone(d.canvasPosterBitmaps)}
		}
		d.deferUIEffect(func() {
			p.context.Post(func() {
				if browseChanged && p.focusedAsset.Valid() && p.focusedAsset.Focused() {
					p.restoreAssetID = p.focusedAssetID
				}
				if postersChanged {
					p.posters.Set(posters)
				}
				p.canvas.Set(canvas)
				p.landing.Set(landing)
				p.surface.Set(surface)
				p.lightbox.Set(lightbox)
				p.drawers.Set(drawers)
				p.palette.Set(palette)
				p.contextMenu.Set(contextMenu)
				p.trash.Set(trash)
				p.notice.Set(notice)
				p.assetDialogs.Set(dialogs)
				if repositoryMenuChanged {
					d.uiMu.Lock()
					open := p.lastRepoMenu
					d.uiMu.Unlock()
					p.repositoryMenu.Set(open)
				}
				p.recent.Set(recent)
				p.windowNotice.Set(windowNotice)
				if browseChanged {
					p.browse.Set(&browse)
					p.context.Post(func() { p.restoreAssetID = 0 })
				}
				if detailsChanged {
					p.details.Set(details)
				}
				if promptsChanged {
					p.prompts.Set(&prompts)
				}
				if appearanceChanged {
					p.appearance.Set(appearance)
				}
				if settingsChanged {
					p.settings.Set(&settings)
				}
				if assetsChanged {
					p.assetSelection.Set(assets)
				}
				if inspectorChanged {
					p.inspector.Set(&inspector)
				}
			})
		})
	}
}
