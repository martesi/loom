package nativeui

import (
	"iter"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

type workspacePage uint8

const (
	assetsPage workspacePage = iota
	canvasPage
)

type assetPairingFilter uint8

const (
	pairingAll assetPairingFilter = iota
	pairingPaired
	pairingUnpaired
)

func (filter assetPairingFilter) label() string {
	switch filter {
	case pairingPaired:
		return "Paired"
	case pairingUnpaired:
		return "Unpaired"
	default:
		return "All"
	}
}

type assetAvailabilityFilter uint8

const (
	availabilityAllActive assetAvailabilityFilter = iota
	availabilityMissingActive
)

func (filter assetAvailabilityFilter) label() string {
	return filter.labelFor(assetStatusActive)
}

func (filter assetAvailabilityFilter) labelFor(status assetStatusMode) string {
	if filter == availabilityMissingActive {
		return "Missing " + status.noun()
	}
	return "All " + status.noun()
}

func (filter assetAvailabilityFilter) valid() bool { return filter <= availabilityMissingActive }

func (filter assetAvailabilityFilter) matches(asset service.LibraryRow) bool {
	return filter != availabilityMissingActive || asset.Missing
}

func parseAssetAvailabilityFilter(label string) (assetAvailabilityFilter, bool) {
	return parseAssetAvailabilityFilterForStatus(label, assetStatusActive)
}

func parseAssetAvailabilityFilterForStatus(label string, status assetStatusMode) (assetAvailabilityFilter, bool) {
	switch label {
	case "All " + status.noun():
		return availabilityAllActive, true
	case "Missing " + status.noun():
		return availabilityMissingActive, true
	default:
		return availabilityAllActive, false
	}
}

func (filter assetPairingFilter) valid() bool {
	return filter <= pairingUnpaired
}

func (filter assetPairingFilter) matches(asset service.LibraryRow) bool {
	switch filter {
	case pairingPaired:
		return asset.Paired
	case pairingUnpaired:
		return !asset.Paired
	default:
		return true
	}
}

func parseAssetPairingFilter(label string) (assetPairingFilter, bool) {
	switch label {
	case "All":
		return pairingAll, true
	case "Paired":
		return pairingPaired, true
	case "Unpaired":
		return pairingUnpaired, true
	default:
		return pairingAll, false
	}
}

func workspaceView(data *WorkspaceData, page workspacePage, selectedID int64, errorText string, loading bool, actions workspaceActions, preview previewPane) {
	c := ui.Current()
	theme := c.Theme()
	if page == canvasPage {
		renderCanvasShell(data, selectedID, actions, errorText, loading, theme)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Button("Recent").OnClick(func() {
				if actions.Back != nil {
					actions.Back()
				}
			})
			commandButton := ui.Button("Show commands")
			if actions.CommandPaletteFocus != nil {
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				commandButton.Ref(actions.CommandPaletteFocus)
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			commandButton.OnClick(func() {
				if actions.OpenCommandPalette != nil {
					actions.OpenCommandPalette()
				}
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(data.Repository.Name).Style(s.FontSize(16), s.FontWeight(650), s.TextColor(s.Palette.Text), s.SingleLine(true))
				ui.Text(data.Repository.Path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).TruncateMiddle()
			})
			switchRepository(WorkspaceToolbarData{
				Repository: data.Repository, Repositories: actions.Repositories,
			}, WorkspaceToolbarActions{
				SelectRepository: actions.SelectRepository, ReadRepositories: actions.ReadRepositories,
				RepositoryMenuOpen: actions.RepositoryMenuOpen,
				RepoSwitcherOpen:   actions.RepoSwitcherOpen, RepoSwitcherFocus: actions.RepoSwitcherFocus,
				RefreshRepoSwitcher: actions.RefreshRepoSwitcher,
				RepoWindowIsOpen:    actions.RepoWindowIsOpen,
			}, theme)
			assetCount := len(data.Assets)
			if page == assetsPage {
				assetCount = len(data.assetSnapshot(actions.AssetStatus))
				if actions.AssetFolder != nil {
					assetCount = len(actions.AssetFolder.rows)
				}
			}
			ui.Textf("%d assets", assetCount).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Button("Assets").OnClick(func() {
				if actions.SetPage != nil {
					actions.SetPage(assetsPage)
				}
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.Button("Canvas").OnClick(func() {
				if actions.SetPage != nil {
					actions.SetPage(canvasPage)
				}
			})
			repositoryActions(WorkspaceToolbarActions{
				OpenSettings: actions.OpenSettings, OpenPromptLibrary: actions.OpenPromptLibrary,
				ImportMedia: actions.ImportMedia, ImportMediaAvailable: actions.ImportMediaAvailable, RepositoryActionsFocus: actions.RepositoryActionsFocus,
			}, theme)
			if actions.ReadAssetBrowse != nil {
				ui.Show(func() bool { return actions.ReadAssetBrowse().folder == nil && actions.SetAssetSearch != nil }, func() {
					renderAssetSearch(actions)
				})
				ui.Show(func() bool { return actions.ReadAssetBrowse().folder != nil || actions.SetAssetSearch == nil }, func() {
					ui.Spacer().Style(s.Grow(1))
				})
			} else if page == assetsPage && actions.AssetFolder == nil && actions.SetAssetSearch != nil {
				renderAssetSearch(actions)
			} else {
				ui.Spacer().Style(s.Grow(1))
			}
			if page == assetsPage && actions.SetAssetGallery != nil {
				renderAssetLayoutChoice(actions)
			}
		})
		if actions.ReadShellNotice == nil {
			assetWorkspaceFeedback(errorText, actions, theme)
		} else {
			ui.DynamicOn(actions.ReadShellNotice, func(notice desktopShellNotice) {
				current := actions
				current.CameraStatus, current.ArrangeStatus, current.ModeStatus = notice.camera, notice.arrange, notice.mode
				assetWorkspaceFeedback(notice.errorText, current, theme)
			})
		}
		ui.Text("Opening may register images, repair dimensions, or permanently purge trash older than 30 days.").
			Style(s.Padding(10, 16), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if loading {
			ui.Text("Loading repository data…").Style(s.Padding(10, 16), s.TextColor(s.Palette.TextMuted))
		}
		gallery := galleryControls{ui.NewSignal(false), ui.NewSignal(false)}
		if actions.ReadAssetBrowse == nil {
			assetsWorkspace(data, selectedID, actions, theme, preview, gallery)
		} else {
			ui.Dynamic(func() {
				actions.ReadAssetBrowse()
				current := actions.RefreshAssetActions()
				current.ReadAssetBrowse, current.ReadAssetDetails = actions.ReadAssetBrowse, actions.ReadAssetDetails
				current.RefreshAssetActions, current.AssetsPoster = actions.RefreshAssetActions, actions.AssetsPoster
				assetsWorkspace(data, selectedID, current, theme, preview, gallery)
			})
		}
		renderWorkspaceFocusNotice(actions, theme)
	})
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
type workspaceActions struct {
	WindowFocusNotice      *repositoryFocusNotice
	ReadWindowFocusNotice  func() *repositoryFocusNotice
	Back                   func()
	OpenCommandPalette     func()
	CanvasAction           func(string)
	CanvasShortcut         func(string) shortcutChord
	CanvasDismissedNotice  *string
	CanvasCanReset         bool
	CanvasResetReady       func() bool
	CanvasCanConnect       bool
	CanvasConnectAction    func(canvasConnectTool)
	CanvasAssetsOpen       bool
	CanvasInspectorOpen    bool
	AssetsOwnSelection     bool
	CommandPaletteFocus    *ui.Element
	SetPage                func(workspacePage)
	SelectAsset            func(int64)
	ClickAssetListRow      func(int64, ui.Modifiers)
	AssetRowDrag           func(ui.Element, service.LibraryRow)
	AssetRowMenu           func(ui.Element, int64)
	SelectedAssetIDs       []int64
	AssetSelected          func(drawer bool, id int64) bool
	OpenLightbox           func(int64)
	OpenInspector          func()
	SetCanvasPosters       func(*ui.Painter, *service.CanvasData, []canvasPosterKey, []canvasPosterProjection)
	SetAssetsPosters       func([]canvasPosterKey)
	AssetsPoster           func(canvasPosterKey) *ui.Bitmap
	CanvasPoster           func(canvasPosterKey) *ui.Bitmap
	CanvasPosterRevision   func() uint64
	CanvasFrame            func() canvasFrameState
	CanvasDrawerState      func() canvasDrawerView
	CanvasDrawerActions    func() canvasDrawerActions
	CanvasModeReady        func() bool
	CanvasFitReady         func() bool
	CanvasPromotedPoster   func(*ui.Painter, *service.CanvasData, canvasPosterProjection) *ui.Bitmap
	SelectedCanvasIDs      []int64
	CanvasPointer          func(surfaceInput, canvasFrame) bool
	RenderCanvasMenu       func()
	RenderCanvasEdgeKeys   func(ui.Element, func() canvasFrame)
	RenderCanvasConnect    func()
	CanvasConnect          canvasConnectTool
	Drawers                canvasDrawerActions
	CanvasDrop             func([]string)
	WorkspaceGeneration    uint64
	CanvasCardFocus        *ui.Element
	AssetRowFocus          *ui.Element
	AssetFocused           func(int64, ui.Element)
	RestoreAssetFocus      func() int64
	CanvasGesture          canvasPointerGesture
	CanvasNudge            func(chronolayout.Point, bool) bool
	CanvasResize           bool
	AssetStatus            assetStatusMode
	SetAssetStatus         func(assetStatusMode)
	PairingFilter          assetPairingFilter
	SetPairingFilter       func(assetPairingFilter)
	AvailabilityFilter     assetAvailabilityFilter
	SetAvailabilityFilter  func(assetAvailabilityFilter)
	TagFilterKey           int
	TagFilterCatalog       assetTagFilterCatalog
	SetTagFilter           func(int)
	ClearAssetFilters      func()
	ChangeMode             func(string)
	ModeStatus             string
	ReconciliationRequired bool
	ReadShellNotice        func() desktopShellNotice
	ReadAssetBrowse        func() *assetBrowsePresentation
	ReadAssetDetails       func() assetDetailsPresentation
	ReadDrawerSelection    func() []int64
	RefreshAssetActions    func() workspaceActions
	ReloadCanvas           func()
	Fit                    func()
	FitSelection           func()
	FocusCanvas            bool
	ToggleFocusCanvas      func()
	CanvasInteractive      bool
	CanvasHost             *ui.Element
	CameraStatus           string
	Arrange                func()
	ArrangeEnabled         bool
	ArrangeStatus          string
	EditCanvasSelection    func(string)
	SelectedCanvasEdges    []int64
	CanvasCurveObserver    func() func([]canvasDrawnCurve)
	Repositories           []repoapp.Repository
	ReadRepositories       func() []repoapp.Repository
	RepositoryMenuOpen     *ui.Signal[bool]
	SelectRepository       func(string)
	RepoSwitcherOpen       *bool
	RepoSwitcherFocus      *ui.Element
	RefreshRepoSwitcher    func()
	RepoWindowIsOpen       func(string) bool
	OpenPromptLibrary      func()
	OpenSettings           func()
	RepositoryActionsFocus *ui.Element
	ImportMedia            func()
	ImportMediaAvailable   func() bool
	AssetFolder            *assetFolderView
	AssetFolderDrop        func(ui.Element, string)
	AssetFolderMoveNotice  string
	RevealAssetID          int64
	ChangeAssetFolder      func(string)
	NewAssetFolder         func()
	ShowAllAssets          func()
	UpdateTrash            func()
	BatchTrash             assetListTrashAction
	PurgeTrash             func()
	RetryTrashCleanup      func()
	AssetGallery           bool
	SelectAllAssets        func()
	SetAssetGallery        func(bool)
	AssetSearch            string
	AssetSearchFocus       *ui.Element
	TakeAssetSearchFocus   func() bool
	SetAssetSearch         func(string)
	AssetViews             assetSavedViewActions
	GalleryOptions         assetGalleryOptions
	SetGalleryOptions      func(assetGalleryOptions)
	AssetSort              assetSortOrder
	AssetOrder             []int
	AssetOrderStatus       assetStatusMode
	AssetDetailsScroll     *ui.ScrollState
	UndatedAssetCount      bool
	SetAssetSort           func(assetSortOrder)
	NavigateAsset          func(int64)
	FilterNotice           string
}

func assetNavigatorRows(data *WorkspaceData, actions workspaceActions) ([]service.LibraryRow, iter.Seq[int], workspaceActions) {
	assets := data.assetSnapshot(actions.AssetStatus)
	if folder := actions.AssetFolder; folder != nil {
		assets = folder.rows
		actions.AssetGallery = false
		actions.AssetOrder = nil
		actions.PairingFilter, actions.AvailabilityFilter, actions.TagFilterKey = pairingAll, availabilityAllActive, 0
		actions.SetAssetStatus, actions.SetAssetSort = nil, nil
		actions.SetPairingFilter, actions.SetAvailabilityFilter, actions.SetTagFilter, actions.ClearAssetFilters = nil, nil, nil, nil
	} else {
		actions.OpenLightbox = nil
	}
	order := actions.AssetOrder
	if folder := actions.AssetFolder; folder != nil {
		order = folder.visibleOrder(actions.AssetSort)
	} else if actions.AssetOrderStatus != actions.AssetStatus {
		order = nil
	}
	search := newAssetSearchFilter(actions.AssetSearch, data.Repository.Path)
	visible := visibleAssetIndices(assets, order, func(row service.LibraryRow) bool {
		return actions.PairingFilter.matches(row) && actions.AvailabilityFilter.matches(row) &&
			actions.TagFilterCatalog.matches(row, actions.TagFilterKey) && (actions.AssetFolder != nil || search.matches(row))
	})
	return assets, visible, actions
}

func assetsWorkspace(data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme, preview previewPane, gallery galleryControls) {
	assets, visible, actions := assetNavigatorRows(data, actions)
	var selected *service.LibraryRow
	visibleCount := 0
	for range visible {
		visibleCount++
	}
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		if actions.AssetGallery {
			selected = renderAssetGallery(assets, visible, selectedID, actions, theme, preview)
		} else {
			selected = renderAssetList(assets, visible, selectedID, actions, theme, preview,
				visibleCount, len(data.PendingTrashCleanup))
		}
		if actions.ReadAssetDetails == nil {
			renderAssetDetails(selected, data, actions, theme, preview, len(assets), visibleCount, gallery)
		} else {
			ui.Dynamic(func() {
				details := actions.ReadAssetDetails()
				current := actions.RefreshAssetActions()
				var picked *service.LibraryRow
				for i := range visible {
					if assets[i].ID == details.primary {
						picked = &assets[i]
						break
					}
				}
				renderAssetDetails(picked, data, current, theme, details.preview, len(assets), visibleCount, gallery)
			})
		}
	})
}

func renderAssetList(assets []service.LibraryRow, visible iter.Seq[int], selectedID int64,
	actions workspaceActions, theme *ui.Theme, preview previewPane, visibleCount, pendingTrash int,
) *service.LibraryRow {
	var selected *service.LibraryRow
	list := ui.ScrollView().Key(actions.WorkspaceGeneration).Style(s.Width(280), s.MinHeight(0), s.Height(s.Fill), s.Padding(8)).Focusable().
		Role(ui.RoleRegion).Label("Asset list")
	var paint *assetPosterPaint
	if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
		paint = &assetPosterPaint{}
		// Child wells collect only pixels inside the scroll clip. Submit once per paint.
		observeAssetPosters(list, actions, paint)
	}
	list.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			renderAssetBrowseControls(actions, theme, len(assets), visibleCount, pendingTrash)
			selected = renderAssetListRows(assets, visible, selectedID, actions, theme, preview, paint)
			if actions.RevealAssetID == 0 {
				restoreMissingAssetFocus(actions.AssetRowFocus, list)
			}
		})
	})
	return selected
}

func renderAssetDetails(selected *service.LibraryRow, data *WorkspaceData,
	actions workspaceActions, theme *ui.Theme, preview previewPane, assetCount, visibleCount int, gallery galleryControls,
) {
	// TODO(mygo 1.0): .Background(theme.Surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	details := ui.ScrollView().Style(s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill), s.Padding(20), s.Background(theme.Surface))
	if actions.AssetGallery {
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		details.Style(s.Width(252)).Style(s.NoShrink(true))
	} else {
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		details.Style(s.Grow(1))
	}
	if actions.AssetDetailsScroll != nil {
		details = details.TrackScroll(actions.AssetDetailsScroll)
	}
	details.Role(ui.RoleRegion).Label("Asset details")
	showControls := gallery.show
	details.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(12)).Children(func() {
			if actions.AssetGallery {
				if views := actions.AssetViews.State; views != nil && views.focusPicker {
					showControls.Set(true)
				}
				// TODO(mygo 1.0): this handler changes *showControls, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button("Browse controls").Expanded(showControls).OnClick(func() {
					showControls.Set(!showControls.Peek())
				})
				ui.DynamicOn(showControls.Get, func(show bool) {
					if show {
						renderGalleryOptions(actions, theme, gallery.captions)
						renderAssetBrowseControls(actions, theme, assetCount, visibleCount, len(data.PendingTrashCleanup))
					} else {
						renderAssetBrowseStatus(actions, theme, assetCount, visibleCount)
					}
				})
			}
			if actions.FilterNotice != "" {
				// TODO(mygo 1.0): .TextColor(theme.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(actions.FilterNotice).Style(s.TextColor(theme.Accent))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if selected == nil {
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Select an asset to inspect its repository record.").Style(s.TextColor(theme.TextMuted))
				return
			}
			if actions.AssetGallery {
				// Absolute buttons at opposite edges can overlap in the gallery sidebar.
				// TODO(mygo 1.0): .Gap(theme.Space(1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space(1))).Children(func() {
					renderAssetPreviewActions(selected, actions)
				})
			}
			// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(s.Fill), s.Height(260), s.Padding(8), s.Background(theme.Background)).Children(func() {
				if preview.Bitmap != nil {
					ui.Image(preview.Bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if preview.Status.Text != "" {
					// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(preview.Status.Text).Style(s.TextColor(theme.TextMuted))
				} else if preview.Status.Kind == previewViewLoading {
					// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Loading cached preview…").Style(s.TextColor(theme.TextMuted))
				}
				if !actions.AssetGallery {
					renderAssetPreviewActions(selected, actions)
				}
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if batch := actions.BatchTrash; batch.run != nil {
				ui.Button(batch.label).OnClick(batch.run)
			}
			renderAssetTrashNotice(selected, theme)
			// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			title := ui.Text(selected.FileName).Style(s.FontSize(20), s.FontWeight(650), s.TextColor(theme.Text))
			if actions.AssetGallery {
				// TODO(mygo 1.0): .SingleLine is an attribute now: put s.SingleLine(true) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				title.Style(s.Width(s.Fill)).Style(s.SingleLine(true)).TruncateMiddle()
			}
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(selected.FilePath).Style(s.SingleLine(true), s.FontSize(12), s.TextColor(theme.TextMuted)).TruncateMiddle()
			// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("Image %d · %d × %d", selected.ID, selected.Width, selected.Height).Style(s.FontSize(13), s.TextColor(theme.Text))
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			tags := ui.Textf("Tags: %s", joinTags(selected.Tags)).Style(s.FontSize(12), s.TextColor(theme.TextMuted))
			if actions.AssetGallery {
				// TODO(mygo 1.0): .Wrap is an attribute now: put s.Wrap(true) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				tags.Style(s.Width(s.Fill)).Style(s.Wrap(true))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if selected.PromptText != "" {
				// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Prompt").Style(s.FontWeight(600), s.TextColor(theme.Text))
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(selected.PromptText).Style(s.FontSize(12), s.TextColor(theme.TextMuted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if selected.Missing {
				// TODO(mygo 1.0): .TextColor(theme.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("The source file is missing from disk.").Style(s.TextColor(theme.Danger))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if selected.Trashed {
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("This asset is in Trash.").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
			} else if !selected.Placed {
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Placement is unavailable in this native preview.").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
			} else {
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("This asset is already on the canvas.").Style(s.TextColor(theme.TextMuted))
			}
			renderRelationshipPanel(data, selected.ID, actions, theme)
		})
	})
}
