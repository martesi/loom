package nativeui

import (
	"fmt"
	"slices"
	"strings"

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

func assetListItemLabel(id int64, fileName string) string {
	return fmt.Sprintf("Asset list item %d: %s", id, fileName)
}

func workspaceView(c *ui.Context, data *WorkspaceData, page workspacePage, selectedID int64, errorText string, loading bool, actions workspaceActions, preview previewPane) {
	theme := c.Theme()
	ui.Column(c).Fill().Background(theme.Background).Children(func() {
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
				SelectRepository: actions.SelectRepository, OpenRecentRepositories: actions.OpenRecentRepositories,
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
			}
			repositoryActions(c, WorkspaceToolbarActions{OpenPromptLibrary: actions.OpenPromptLibrary, ImportMedia: actions.ImportMedia}, theme)
			ui.Spacer(c).Grow(1)
			if page == canvasPage {
				if actions.ReconciliationRequired {
					reload := ui.Button(c, "Reload canvas").Disabled(actions.ReloadCanvas == nil)
					if reload.Clicked() && actions.ReloadCanvas != nil {
						actions.ReloadCanvas()
					}
				}
				cameraControls(c, data.Viewport, actions, theme)
				arrangeControl(c, actions, theme)
				canvasHistoryControls(c, actions.CanvasHistory)
			}
		})
		if page == canvasPage {
			// Reserve a stable status region so a newly visible success/error line
			// does not move the canvas and invalidate the camera center or pointer
			// targets while a gesture is completing.
			ui.Box(c).FillWidth().Height(48).Padding(0, 16).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					if actions.ModeStatus != "" {
						color := theme.TextMuted
						if actions.ReconciliationRequired || strings.HasPrefix(actions.ModeStatus, "Mode change failed:") ||
							strings.HasPrefix(actions.ModeStatus, "Canvas reload failed:") {
							color = theme.Danger
						}
						ui.Text(c, actions.ModeStatus).FontSize(11).TextColor(color)
					}
					cameraStatus(c, actions, theme)
					arrangeStatus(c, actions, theme)
				})
			})
		}
		if errorText != "" {
			ui.Text(c, errorText).Padding(10, 16).TextColor(theme.Danger)
		}
		if page != canvasPage && strings.HasPrefix(actions.CameraStatus, "Camera not saved:") {
			ui.Text(c, actions.CameraStatus).Padding(10, 16).TextColor(theme.Danger)
		}
		ui.Text(c, "Opening may register images, repair dimensions, or permanently purge trash older than 30 days.").
			Padding(10, 16).FontSize(12).TextColor(theme.TextMuted)
		if loading {
			ui.Text(c, "Loading repository data…").Padding(10, 16).TextColor(theme.TextMuted)
		}
		if page == canvasPage {
			canvasWorkspace(c, data, selectedID, actions, theme)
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
	OpenLightbox           func(int64)
	OpenInspector          func()
	SetCanvasPosters       func(*service.CanvasData, []canvasPosterKey)
	SetAssetsPosters       func([]canvasPosterKey)
	AssetsPoster           func(canvasPosterKey) *ui.Bitmap
	CanvasPoster           func(canvasPosterKey) *ui.Bitmap
	SelectedCanvasIDs      []int64
	CanvasPointer          func(ui.InputEvent, []displayedCanvasBox) bool
	CanvasDrop             func(*ui.Context, []string)
	CanvasGeneration       uint64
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
	CanvasInteractive      bool
	CanvasHost             *ui.Handle
	CameraStatus           string
	Arrange                func()
	ArrangeEnabled         bool
	ArrangeStatus          string
	CanvasHistory          func(string)
	SelectedCanvasEdge     int64
	NavigateCanvasEdge     func(*ui.Context, int64)
	EditCanvasEdge         func(canvasRelationshipEdit)
	RecordCanvasCurves     func([]canvasDrawnCurve)
	Repositories           []repoapp.Repository
	SelectRepository       func(string)
	OpenRecentRepositories func()
	OpenPromptLibrary      func()
	ImportMedia            func()
	AssetFolder            *assetFolderView
	RevealAssetID          int64
	ChangeAssetFolder      func(string)
	NewAssetFolder         func()
	ShowAllAssets          func()
	UpdateTrash            func()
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

func assetsWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme, preview previewPane) {
	assets := data.assetSnapshot(actions.AssetStatus)
	if folder := actions.AssetFolder; folder != nil {
		assets = folder.rows
		actions.AssetOrder = nil
		actions.PairingFilter, actions.AvailabilityFilter, actions.TagFilterKey = pairingAll, availabilityAllActive, 0
		actions.SetAssetStatus, actions.SetAssetSort = nil, nil
		actions.SetPairingFilter, actions.SetAvailabilityFilter, actions.SetTagFilter, actions.ClearAssetFilters = nil, nil, nil, nil
	}
	var selected *service.LibraryRow
	visibleCount := 0
	for i := range assets {
		if actions.PairingFilter.matches(assets[i]) && actions.AvailabilityFilter.matches(assets[i]) &&
			actions.TagFilterCatalog.matches(assets[i], actions.TagFilterKey) {
			visibleCount++
		}
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		list := ui.Scroll(c).Width(280).MinHeight(0).FillHeight().Padding(8).
			Role(ui.RoleRegion).Label("Asset list")
		var paint *assetPosterPaint
		if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
			paint = &assetPosterPaint{}
			// Child wells collect only pixels inside the scroll clip. Submit once per paint.
			list.Draw(func(_ *ui.Painter, _ ui.Rect) { paint.len = 0 }).
				DrawOver(func(_ *ui.Painter, _ ui.Rect) { actions.SetAssetsPosters(paint.keys[:paint.len]) })
		}
		list.Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				renderAssetFolderNavigation(c, actions, theme)
				if actions.SetAssetStatus != nil {
					value := actions.AssetStatus.label()
					control := ui.Select(c, &value, []string{"Active", "Archived", "Trash"}).
						Label("Asset status").HasPopup(ui.PopupListBox)
					if control.Changed() {
						if status, ok := parseAssetStatusMode(value); ok {
							actions.SetAssetStatus(status)
						}
					}
				}
				if actions.SetPairingFilter != nil {
					value := actions.PairingFilter.label()
					control := ui.Select(c, &value, []string{"All", "Paired", "Unpaired"}).
						Label("Asset pairing").HasPopup(ui.PopupListBox)
					if control.Changed() {
						if filter, ok := parseAssetPairingFilter(value); ok {
							actions.SetPairingFilter(filter)
						}
					}
				}
				if actions.SetAvailabilityFilter != nil {
					value := actions.AvailabilityFilter.labelFor(actions.AssetStatus)
					control := ui.Select(c, &value, []string{
						availabilityAllActive.labelFor(actions.AssetStatus),
						availabilityMissingActive.labelFor(actions.AssetStatus),
					}).
						Label("Source availability").HasPopup(ui.PopupListBox)
					if control.Changed() {
						if filter, ok := parseAssetAvailabilityFilterForStatus(value, actions.AssetStatus); ok {
							actions.SetAvailabilityFilter(filter)
						}
					}
				}
				if actions.AssetFolder == nil {
					ui.Text(c, "Availability uses the snapshot from the last repository load. File access errors count as missing.").
						FontSize(11).TextColor(theme.TextMuted)
				}
				if actions.SetTagFilter != nil {
					value := actions.TagFilterCatalog.labelForKey(actions.TagFilterKey)
					control := ui.Select(c, &value, actions.TagFilterCatalog.labels).
						Label("Asset tags").HasPopup(ui.PopupListBox)
					if control.Changed() {
						if key, ok := actions.TagFilterCatalog.keyForLabel(value); ok {
							actions.SetTagFilter(key)
						}
					}
				}
				if actions.ClearAssetFilters != nil && (actions.PairingFilter != pairingAll ||
					actions.AvailabilityFilter != availabilityAllActive || actions.TagFilterKey != 0) {
					if ui.Button(c, "Clear filters").Label("Clear asset filters").Clicked() {
						actions.ClearAssetFilters()
					}
				}
				if actions.AssetFolder == nil {
					ui.Text(c, actions.TagFilterCatalog.noticeForSnapshot(actions.AssetStatus)).FontSize(11).TextColor(theme.TextMuted)
				}
				if actions.SetAssetSort != nil {
					value := actions.AssetSort.label()
					control := ui.Select(c, &value, []string{"Newest first", "Oldest first", "Name A to Z", "Name Z to A"}).
						Label("Asset sort").HasPopup(ui.PopupListBox)
					if control.Changed() {
						if order, ok := parseAssetSortOrder(value); ok {
							actions.SetAssetSort(order)
						}
					}
				}
				if actions.AssetFolder == nil && actions.UndatedAssetCount && actions.AssetSort <= assetsOldestFirst {
					ui.Text(c, "Some timestamps are not canonical UTC values; those assets remain after dated assets in loaded order.").
						FontSize(11).TextColor(theme.TextMuted)
				}
				if actions.AssetFolder == nil {
					ui.Textf(c, "%d shown of %d %s", visibleCount, len(assets), actions.AssetStatus.labelLower()).
						FontSize(11).TextColor(theme.TextMuted)
				}
				if actions.AssetFolder != nil {
					if !actions.AssetFolder.pending && !actions.AssetFolder.failed && len(assets) == 0 {
						ui.Text(c, "No image assets in this folder.").TextColor(theme.TextMuted)
					}
				} else if visibleCount == 0 && len(assets) == 0 {
					if actions.AssetStatus == assetStatusTrashed {
						ui.Text(c, "Trash is empty.").Padding(12).TextColor(theme.TextMuted)
					} else if actions.AssetStatus == assetStatusArchived {
						ui.Text(c, "No archived assets in this repository.").Padding(12).TextColor(theme.TextMuted)
					} else {
						ui.Text(c, "No image assets in this repository.").Padding(12).TextColor(theme.TextMuted)
					}
				} else if visibleCount == 0 {
					message := "No " + actions.AssetStatus.noun() + " match these filters."
					if actions.AvailabilityFilter == availabilityMissingActive &&
						actions.TagFilterKey == 0 && actions.PairingFilter == pairingAll {
						message = "No missing " + actions.AssetStatus.noun() + " in this repository."
					} else if actions.AvailabilityFilter == availabilityAllActive &&
						actions.TagFilterKey != 0 && actions.PairingFilter == pairingAll {
						message = "No " + actions.AssetStatus.noun() + " carry this tag."
					} else if actions.AvailabilityFilter == availabilityAllActive &&
						actions.TagFilterKey == 0 && actions.PairingFilter == pairingPaired {
						if actions.AssetStatus == assetStatusArchived {
							message = "No paired archived assets in this repository."
						} else {
							message = "No paired assets in this repository."
						}
					} else if actions.AvailabilityFilter == availabilityAllActive &&
						actions.TagFilterKey == 0 && actions.PairingFilter == pairingUnpaired {
						if actions.AssetStatus == assetStatusArchived {
							message = "No unpaired archived assets in this repository."
						} else {
							message = "No unpaired assets in this repository."
						}
					}
					ui.Text(c, message).Padding(12).TextColor(theme.TextMuted)
				}
				for position := 0; position < len(assets); position++ {
					i := position
					if len(actions.AssetOrder) == len(assets) && actions.AssetOrderStatus == actions.AssetStatus {
						i = actions.AssetOrder[position]
					}
					asset := assets[i]
					if !actions.PairingFilter.matches(asset) || !actions.AvailabilityFilter.matches(asset) ||
						!actions.TagFilterCatalog.matches(asset, actions.TagFilterKey) {
						continue
					}
					if asset.ID == selectedID {
						selected = &assets[i]
					}
					primary := asset.ID == selectedID
					isSelected := primary || slices.Contains(actions.SelectedCanvasIDs, asset.ID)
					cardPreview := previewPane{}
					if primary {
						cardPreview = preview
					}
					var poster *ui.Bitmap
					var observe func(*ui.Painter, ui.Rect)
					if paint != nil && !primary && asset.ID > 0 && !asset.Missing && !asset.Trashed {
						key := assetPosterKey(asset)
						poster = actions.AssetsPoster(key)
						observe = func(p *ui.Painter, bounds ui.Rect) { paint.add(key, bounds, p.Visible()) }
					}
					row := assetImageCard(c, asset, isSelected, cardPreview, poster, observe, theme).Checked(isSelected)
					if actions.RevealAssetID > 0 && actions.RevealAssetID == asset.ID {
						row.Focus()
						row.ScrollIntoView()
					}
					if row.DoubleClicked() && actions.OpenLightbox != nil {
						actions.OpenLightbox(asset.ID)
					}
					if row.Clicked() && actions.SelectAsset != nil {
						actions.SelectAsset(asset.ID)
					}
				}
			})
		})
		details := ui.Scroll(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Padding(20).Background(theme.Surface)
		if actions.AssetDetailsScroll != nil {
			details = details.TrackScroll(actions.AssetDetailsScroll)
		}
		details.Role(ui.RoleRegion).Label("Asset details").Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Gap(12).Children(func() {
				if actions.FilterNotice != "" {
					ui.Text(c, actions.FilterNotice).TextColor(theme.Accent)
				}
				if selected == nil {
					ui.Text(c, "Select an asset to inspect its repository record.").TextColor(theme.TextMuted)
					return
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
					if actions.OpenInspector != nil {
						edit := ui.Button(c, "Edit metadata").Absolute().Top(8).Left(8)
						if edit.Clicked() {
							actions.OpenInspector()
						}
					}
					if actions.OpenLightbox != nil && !selected.Trashed {
						open := ui.Button(c, "Open image preview").Absolute().Top(8).Right(8)
						if open.Clicked() {
							actions.OpenLightbox(selected.ID)
						}
					}
					if actions.UpdateTrash != nil {
						label := "Move to trash"
						if selected.Trashed {
							label = "Restore from trash"
						}
						if ui.Button(c, label).Absolute().Bottom(8).Right(8).Clicked() {
							actions.UpdateTrash()
						}
					}
				})
				ui.Text(c, selected.FileName).FontSize(20).FontWeight(650).TextColor(theme.Text)
				ui.Text(c, selected.FilePath).SingleLine().TruncateMiddle().FontSize(12).TextColor(theme.TextMuted)
				ui.Textf(c, "Image %d · %d × %d", selected.ID, selected.Width, selected.Height).FontSize(13).TextColor(theme.Text)
				ui.Text(c, fmt.Sprintf("Tags: %s", joinTags(selected.Tags))).FontSize(12).TextColor(theme.TextMuted)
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
	})
}

func joinTags(tags []string) string {
	if len(tags) == 0 {
		return "None"
	}
	result := tags[0]
	for _, tag := range tags[1:] {
		result += ", " + tag
	}
	return result
}
