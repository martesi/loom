package nativeui

import (
	"fmt"
	"iter"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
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

func workspaceView(c *ui.Context, data *WorkspaceData, page workspacePage, selectedID int64, errorText string, loading bool, actions workspaceActions, preview previewPane) {
	theme := c.Theme()
	ui.Column(c).Fill().Background(theme.Background).Children(func() {
		if page == canvasPage && actions.FocusCanvas {
			_, height := c.Size()
			canvasWorkspace(c, data, selectedID, actions, theme)
			if actions.RenderCanvasConnect != nil {
				actions.RenderCanvasConnect(c)
			}
			ui.Row(c).Absolute().Left(0).Top(max(0, height/2-17)).Children(func() {
				exit := ui.ButtonBase(c.Key("exit-focus-canvas")).Label("Exit Focus Canvas").Height(34).Padding(0, 8).Radius(6).
					Background(theme.Surface).Border(1, theme.Border).Disabled(actions.ToggleFocusCanvas == nil)
				reveal := exit.Hovered() || exit.Focused()
				exit.Children(func() {
					label := "›"
					if reveal {
						label = "Exit Focus Canvas"
					}
					ui.Text(c, label).FontSize(12).TextColor(theme.Text).SingleLine()
				})
				if exit.Clicked() && actions.ToggleFocusCanvas != nil {
					actions.ToggleFocusCanvas()
				}
			})
			return
		}
		ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Recent").Clicked() && actions.Back != nil {
				actions.Back()
			}
			commandButton := ui.Button(c, "Show commands")
			if actions.CommandPaletteFocus != nil {
				commandButton.Bind(actions.CommandPaletteFocus)
			}
			if commandButton.Clicked() && actions.OpenCommandPalette != nil {
				actions.OpenCommandPalette()
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, data.Repository.Name).FontSize(16).FontWeight(650).TextColor(theme.Text).SingleLine()
				ui.Text(c, data.Repository.Path).FontSize(11).TextColor(theme.TextMuted).SingleLine().TruncateMiddle()
			})
			switchRepository(c, WorkspaceToolbarData{
				Repository: data.Repository, Repositories: actions.Repositories,
			}, WorkspaceToolbarActions{
				SelectRepository: actions.SelectRepository,
				RepoSwitcherOpen: actions.RepoSwitcherOpen, RepoSwitcherFocus: actions.RepoSwitcherFocus,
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
			ui.Textf(c, "%d assets", assetCount).FontSize(12).TextColor(theme.TextMuted)
		})
		ui.Row(c).FillWidth().Padding(8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Assets").Clicked() && actions.SetPage != nil {
				actions.SetPage(assetsPage)
			}
			if ui.Button(c, "Canvas").Clicked() && actions.SetPage != nil {
				actions.SetPage(canvasPage)
			}
			if page == canvasPage {
				modeControls(c, WorkspaceToolbarData{
					Mode: normalizeCanvasMode(data.Mode), Ready: actions.ModeReady,
				}, WorkspaceToolbarActions{ChangeMode: actions.ChangeMode}, theme)
				if focus := ui.Button(c.Key("enter-focus-canvas"), "Focus Canvas").Disabled(actions.ToggleFocusCanvas == nil); focus.Clicked() && actions.ToggleFocusCanvas != nil {
					actions.ToggleFocusCanvas()
				}
				if normalizeCanvasMode(data.Mode) == string(workspaceToolbarEdit) {
					if ui.Button(c, "Assets shelf").Checked(actions.CanvasAssetsShelf != nil).Disabled(actions.ToggleCanvasAssets == nil).Clicked() && actions.ToggleCanvasAssets != nil {
						actions.ToggleCanvasAssets()
					}
				}
			}
			repositoryActions(c, WorkspaceToolbarActions{
				OpenSettings: actions.OpenSettings, OpenPromptLibrary: actions.OpenPromptLibrary,
				ImportMedia: actions.ImportMedia, RepositoryActionsFocus: actions.RepositoryActionsFocus,
			}, theme)
			if page == assetsPage && actions.AssetFolder == nil && actions.SetAssetSearch != nil {
				renderAssetSearch(c, actions)
			} else {
				ui.Spacer(c).Grow(1)
			}
			if page == assetsPage && actions.SetAssetGallery != nil {
				renderAssetLayoutChoice(c, actions)
			}
		})
		if page == canvasPage {
			width, _ := c.Size()
			renderHistory := func() {
				arrangeControl(c, actions, theme)
				canvasHistoryControls(c, actions.CanvasHistory)
				if actions.ReconciliationRequired {
					if reload := ui.Button(c, "Reload canvas").Disabled(actions.ReloadCanvas == nil); reload.Clicked() && actions.ReloadCanvas != nil {
						actions.ReloadCanvas()
					}
				}
			}
			ui.Row(c.Key("canvas-camera-tools")).FillWidth().Padding(0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				cameraControls(c, data.Viewport, actions, theme)
				if width >= 900 {
					ui.Spacer(c).Grow(1)
					renderHistory()
				}
			})
			if width < 900 {
				ui.Row(c.Key("canvas-history-tools")).FillWidth().Padding(4, 16).Gap(8).AlignItems(ui.Center).Children(renderHistory)
			}
		}
		workspaceFeedback(c, page, data.Mode, errorText, actions, theme)
		if page == canvasPage {
			renderCanvasDrawerControls(c, actions.Drawers, theme)
		}
		ui.Text(c, "Opening may register images, repair dimensions, or permanently purge trash older than 30 days.").
			Padding(10, 16).FontSize(12).TextColor(theme.TextMuted)
		if loading {
			ui.Text(c, "Loading repository data…").Padding(10, 16).TextColor(theme.TextMuted)
		}
		if page == canvasPage {
			canvasWorkspace(c, data, selectedID, actions, theme)
			if actions.RenderCanvasConnect != nil {
				actions.RenderCanvasConnect(c)
			}
		} else {
			assetsWorkspace(c, data, selectedID, actions, theme, preview)
		}
	})
}

type workspaceActions struct {
	Back                   func()
	OpenCommandPalette     func()
	CommandPaletteFocus    *ui.Handle
	SetPage                func(workspacePage)
	SelectAsset            func(int64)
	ClickAssetListRow      func(int64, ui.Modifiers)
	AssetRowDrag           func(ui.Element, service.LibraryRow)
	AssetRowMenu           func(ui.Element, int64)
	SelectedAssetIDs       []int64
	OpenLightbox           func(int64)
	PreviewSelectedAsset   func()
	OpenInspector          func()
	SetCanvasPosters       func(*ui.Painter, *service.CanvasData, []canvasPosterKey, []canvasPosterProjection)
	SetAssetsPosters       func([]canvasPosterKey)
	AssetsPoster           func(canvasPosterKey) *ui.Bitmap
	CanvasPoster           func(canvasPosterKey) *ui.Bitmap
	CanvasPromotedPoster   func(*ui.Painter, *service.CanvasData, canvasPosterProjection) *ui.Bitmap
	SelectedCanvasIDs      []int64
	CanvasPointer          func(ui.InputEvent, []displayedCanvasBox) bool
	RenderCanvasMenu       func(*ui.Context)
	RenderCanvasEdgeKeys   func(*ui.Context, ui.Element, []canvasDrawnCurve)
	RenderCanvasConnect    func(*ui.Context)
	CanvasConnect          canvasConnectTool
	CanvasAssetsShelf      *canvasAssetsShelfView
	Drawers                canvasDrawerActions
	ToggleCanvasAssets     func()
	CanvasDrop             func(*ui.Context, []string)
	WorkspaceGeneration    uint64
	CanvasCardFocus        *ui.Handle
	AssetRowFocus          *ui.Handle
	CanvasGesture          canvasPointerGesture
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
	ChangeCamera           func(service.Viewport)
	ModeReady              bool
	ChangeMode             func(string)
	ModeStatus             string
	ReconciliationRequired bool
	ReloadCanvas           func()
	Fit                    func()
	FitSelection           func()
	FocusCanvas            bool
	ToggleFocusCanvas      func()
	CanvasInteractive      bool
	CanvasHost             *ui.Handle
	CameraStatus           string
	Arrange                func()
	ArrangeEnabled         bool
	ArrangeStatus          string
	CanvasHistory          func(string)
	EditCanvasSelection    func(string)
	SelectedCanvasEdges    []int64
	NavigateCanvasEdge     func(*ui.Context, int64)
	EditCanvasEdge         func(canvasRelationshipEdit)
	ObserveCanvasCurves    func([]canvasDrawnCurve)
	Repositories           []repoapp.Repository
	SelectRepository       func(string)
	RepoSwitcherOpen       *bool
	RepoSwitcherFocus      *ui.Handle
	RefreshRepoSwitcher    func()
	RepoWindowIsOpen       func(string) bool
	OpenPromptLibrary      func()
	OpenSettings           func()
	RepositoryActionsFocus *ui.Handle
	ImportMedia            func()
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
	AssetSearchFocus       *ui.Handle
	SetAssetSearch         func(string)
	AssetViews             assetSavedViewActions
	GalleryOptions         assetGalleryOptions
	SetGalleryOptions      func(assetGalleryOptions)
	AssetSort              assetSortOrder
	AssetOrder             []int
	AssetOrderStatus       assetStatusMode
	AssetDetailsScroll     *ui.ScrollState
	CanvasRelScroll        *ui.ScrollState
	UndatedAssetCount      bool
	SetAssetSort           func(assetSortOrder)
	NavigateAsset          func(int64)
	FilterNotice           string
}

func assetNavigatorRows(data *WorkspaceData, actions workspaceActions) ([]service.LibraryRow, iter.Seq[int], workspaceActions) {
	assets := data.assetSnapshot(actions.AssetStatus)
	if folder := actions.AssetFolder; folder != nil {
		assets = folder.rows
		actions.AssetOrder = nil
		actions.PairingFilter, actions.AvailabilityFilter, actions.TagFilterKey = pairingAll, availabilityAllActive, 0
		actions.SetAssetStatus, actions.SetAssetSort = nil, nil
		actions.SetPairingFilter, actions.SetAvailabilityFilter, actions.SetTagFilter, actions.ClearAssetFilters = nil, nil, nil, nil
	}
	order := actions.AssetOrder
	if actions.AssetOrderStatus != actions.AssetStatus {
		order = nil
	}
	search := newAssetSearchFilter(actions.AssetSearch, data.Repository.Path)
	visible := visibleAssetIndices(assets, order, func(row service.LibraryRow) bool {
		return actions.PairingFilter.matches(row) && actions.AvailabilityFilter.matches(row) &&
			actions.TagFilterCatalog.matches(row, actions.TagFilterKey) && (actions.AssetFolder != nil || search.matches(row))
	})
	return assets, visible, actions
}

func assetsWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme, preview previewPane) {
	assets, visible, actions := assetNavigatorRows(data, actions)
	var selected *service.LibraryRow
	visibleCount := 0
	for range visible {
		visibleCount++
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		if actions.AssetGallery {
			selected = renderAssetGallery(c, assets, visible, selectedID, actions, theme, preview)
		} else {
			selected = renderAssetList(c, assets, visible, selectedID, actions, theme, preview,
				visibleCount, len(data.PendingTrashCleanup))
		}
		renderAssetDetails(c, selected, data, actions, theme, preview, len(assets), visibleCount)
	})
}

func renderAssetList(c *ui.Context, assets []service.LibraryRow, visible iter.Seq[int], selectedID int64,
	actions workspaceActions, theme *ui.Theme, preview previewPane, visibleCount, pendingTrash int,
) *service.LibraryRow {
	var selected *service.LibraryRow
	list := ui.Scroll(c.Key(actions.WorkspaceGeneration)).Width(280).MinHeight(0).FillHeight().Padding(8).Focusable().
		Role(ui.RoleRegion).Label("Asset list")
	var paint *assetPosterPaint
	if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
		paint = &assetPosterPaint{}
		// Child wells collect only pixels inside the scroll clip. Submit once per paint.
		observeAssetPosters(list, actions, paint)
	}
	list.Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			renderAssetBrowseControls(c, actions, theme, len(assets), visibleCount, pendingTrash)
			selected = renderAssetListRows(c, assets, visible, selectedID, actions, theme, preview, paint)
			if actions.RevealAssetID == 0 {
				restoreMissingAssetFocus(c, actions.AssetRowFocus, list)
			}
		})
	})
	return selected
}

func renderAssetDetails(c *ui.Context, selected *service.LibraryRow, data *WorkspaceData,
	actions workspaceActions, theme *ui.Theme, preview previewPane, assetCount, visibleCount int,
) {
	details := ui.Scroll(c).MinWidth(0).MinHeight(0).FillHeight().Padding(20).Background(theme.Surface)
	if actions.AssetGallery {
		details.Width(252).Shrink(0)
	} else {
		details.Grow(1)
	}
	if actions.AssetDetailsScroll != nil {
		details = details.TrackScroll(actions.AssetDetailsScroll)
	}
	details.Role(ui.RoleRegion).Label("Asset details")
	showControls := ui.Local(details, "gallery-browse-controls", func() bool { return false })
	details.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(12).Children(func() {
			if actions.AssetGallery {
				if views := actions.AssetViews.State; views != nil && views.focusPicker {
					*showControls = true
				}
				if ui.Button(c, "Browse controls").Expanded(*showControls).Clicked() {
					*showControls = !*showControls
				}
				if *showControls {
					renderGalleryOptions(c, actions, theme)
					renderAssetBrowseControls(c, actions, theme, assetCount, visibleCount, len(data.PendingTrashCleanup))
				} else {
					renderAssetBrowseStatus(c, actions, theme, assetCount, visibleCount)
				}
			}
			if actions.FilterNotice != "" {
				ui.Text(c, actions.FilterNotice).TextColor(theme.Accent)
			}
			if selected == nil {
				ui.Text(c, "Select an asset to inspect its repository record.").TextColor(theme.TextMuted)
				return
			}
			if actions.AssetGallery {
				// Absolute buttons at opposite edges can overlap in the gallery sidebar.
				ui.Column(c).FillWidth().Gap(theme.Space(1)).Children(func() {
					renderAssetPreviewActions(c, selected, actions)
				})
			}
			ui.Box(c).FillWidth().Height(260).Padding(8).Background(theme.Background).Children(func() {
				if preview.Bitmap != nil {
					ui.Image(c, preview.Bitmap).Fill().Fit(ui.Contain)
				}
				if preview.Status.Text != "" {
					ui.Text(c, preview.Status.Text).TextColor(theme.TextMuted)
				} else if preview.Status.Kind == previewViewLoading {
					ui.Text(c, "Loading cached preview…").TextColor(theme.TextMuted)
				}
				if !actions.AssetGallery {
					renderAssetPreviewActions(c, selected, actions)
				}
			})
			if batch := actions.BatchTrash; batch.run != nil && ui.Button(c, batch.label).Clicked() {
				batch.run()
			}
			renderAssetTrashNotice(c, selected, theme)
			title := ui.Text(c, selected.FileName).FontSize(20).FontWeight(650).TextColor(theme.Text)
			if actions.AssetGallery {
				title.FillWidth().SingleLine().TruncateMiddle()
			}
			ui.Text(c, selected.FilePath).SingleLine().TruncateMiddle().FontSize(12).TextColor(theme.TextMuted)
			ui.Textf(c, "Image %d · %d × %d", selected.ID, selected.Width, selected.Height).FontSize(13).TextColor(theme.Text)
			tags := ui.Text(c, fmt.Sprintf("Tags: %s", joinTags(selected.Tags))).FontSize(12).TextColor(theme.TextMuted)
			if actions.AssetGallery {
				tags.FillWidth().Wrap()
			}
			if selected.PromptText != "" {
				ui.Text(c, "Prompt").FontWeight(600).TextColor(theme.Text)
				ui.Text(c, selected.PromptText).FontSize(12).TextColor(theme.TextMuted).Wrap()
			}
			if selected.Missing {
				ui.Text(c, "The source file is missing from disk.").TextColor(theme.Danger)
			}
			if selected.Trashed {
				ui.Text(c, "This asset is in Trash.").FontSize(12).TextColor(theme.TextMuted)
			} else if !selected.Placed {
				ui.Text(c, "Placement is unavailable in this native preview.").FontSize(12).TextColor(theme.TextMuted)
			} else {
				ui.Text(c, "This asset is already on the canvas.").TextColor(theme.TextMuted)
			}
			renderRelationshipPanel(c, data, selected.ID, actions, theme)
		})
	})
}
