package nativeui

import (
	"fmt"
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
			repositoryActions(c, WorkspaceToolbarActions{OpenPromptLibrary: actions.OpenPromptLibrary}, theme)
			ui.Spacer(c).Grow(1)
			if page == canvasPage {
				cameraControls(c, data.Viewport, actions, theme)
			}
		})
		if errorText != "" {
			ui.Text(c, errorText).Padding(10, 16).TextColor(theme.Danger)
		}
		if page != canvasPage && strings.HasPrefix(actions.CameraStatus, "Camera not saved:") {
			ui.Text(c, actions.CameraStatus).Padding(10, 16).TextColor(theme.Danger)
		}
		ui.Text(c, "Non-editable preview. Opening may register images, repair dimensions, or permanently purge trash older than 30 days.").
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
	CanvasHost             *ui.Handle
	CameraStatus           string
	Repositories           []repoapp.Repository
	SelectRepository       func(string)
	OpenRecentRepositories func()
	OpenPromptLibrary      func()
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
	var selected *service.LibraryRow
	visibleCount := 0
	for i := range assets {
		if actions.PairingFilter.matches(assets[i]) && actions.AvailabilityFilter.matches(assets[i]) &&
			actions.TagFilterCatalog.matches(assets[i], actions.TagFilterKey) {
			visibleCount++
		}
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		ui.Scroll(c).Width(280).MinHeight(0).FillHeight().Padding(8).
			Role(ui.RoleRegion).Label("Asset list").Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				if actions.SetAssetStatus != nil {
					value := actions.AssetStatus.label()
					control := ui.Select(c, &value, []string{"Active", "Archived"}).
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
				ui.Text(c, "Availability uses the snapshot from the last repository load. File access errors count as missing.").
					FontSize(11).TextColor(theme.TextMuted)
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
				ui.Text(c, actions.TagFilterCatalog.noticeForSnapshot(actions.AssetStatus)).FontSize(11).TextColor(theme.TextMuted)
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
				if actions.UndatedAssetCount && actions.AssetSort <= assetsOldestFirst {
					ui.Text(c, "Some timestamps are not canonical UTC values; those assets remain after dated assets in loaded order.").
						FontSize(11).TextColor(theme.TextMuted)
				}
				ui.Textf(c, "%d shown of %d %s", visibleCount, len(assets), actions.AssetStatus.labelLower()).
					FontSize(11).TextColor(theme.TextMuted)
				if visibleCount == 0 && len(assets) == 0 {
					if actions.AssetStatus == assetStatusArchived {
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
					label := assetListItemLabel(asset.ID, asset.FileName)
					row := ui.ButtonBase(c).FillWidth().MinWidth(0).Padding(10).Label(label).Children(func() {
						ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
							ui.Text(c, asset.FileName).FillWidth().SingleLine().Ellipsis("…").FontWeight(600).TextColor(theme.Text)
							status := fmt.Sprintf("%d × %d", asset.Width, asset.Height)
							if asset.Placed {
								status += " · on canvas"
							}
							if asset.Missing {
								status += " · missing"
							}
							ui.Text(c, status).FontSize(11).TextColor(theme.TextMuted)
						})
					})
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
				if !selected.Placed {
					ui.Text(c, "Placement is unavailable in this native preview.").FontSize(12).TextColor(theme.TextMuted)
				} else {
					ui.Text(c, "This asset is already on the canvas.").TextColor(theme.TextMuted)
				}
				renderRelationshipPanel(c, data, selected.ID, actions, theme)
			})
		})
	})
}

func canvasWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	placed := 0
	for _, item := range data.Canvas.Images {
		if item.Placed {
			placed++
		}
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		ui.Textf(c, "Canvas · %d placed · %d relationships · camera %.2f×", placed, len(data.Canvas.Relationships), data.Viewport.Zoom).
			Padding(8, 16).FontSize(12).TextColor(theme.TextMuted)
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			host := ui.Box(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Background(theme.Background).
				Role(ui.RoleRegion).Label("Canvas viewport")
			if actions.CanvasHost != nil {
				host = host.Bind(actions.CanvasHost)
			}
			host.Children(func() {
				width, height := c.Size()
				if placed == 0 {
					ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "The canvas has no placed assets.").FontSize(16).TextColor(theme.TextMuted)
						ui.Text(c, "Placement is unavailable in this native preview.").FontSize(12).TextColor(theme.TextMuted)
					})
					return
				}
				for _, item := range data.Canvas.Images {
					if !item.Placed {
						continue
					}
					x := float32(item.CanvasX*data.Viewport.Zoom + data.Viewport.X)
					y := float32(item.CanvasY*data.Viewport.Zoom + data.Viewport.Y)
					if x > width || y > height || x < -240 || y < -100 {
						continue
					}
					item := item
					label := fmt.Sprintf("%s · %d", item.FileName, item.ID)
					node := ui.ButtonBase(c).Absolute().Left(x).Top(y).Width(220).MinWidth(120).Padding(12).Label(label).Children(func() {
						ui.Column(c).FillWidth().MinWidth(0).Gap(6).Children(func() {
							ui.Text(c, item.FileName).FillWidth().SingleLine().Ellipsis("…").FontWeight(600).TextColor(theme.Text)
							ui.Textf(c, "%d × %d", item.Width, item.Height).FontSize(11).TextColor(theme.TextMuted)
							ui.Textf(c, "x %.0f · y %.0f", item.CanvasX, item.CanvasY).FontSize(11).TextColor(theme.TextMuted)
						})
					})
					if item.ID == selectedID {
						node.Border(1, theme.Accent)
					}
					if node.Clicked() && actions.SelectAsset != nil {
						actions.SelectAsset(item.ID)
					}
				}
			})
			relationships := ui.Scroll(c).Width(300).MinHeight(0).FillHeight().Padding(12).Background(theme.Surface)
			if actions.CanvasRelScroll != nil {
				relationships = relationships.TrackScroll(actions.CanvasRelScroll)
			}
			relationships.Role(ui.RoleRegion).Label("Canvas relationships").Children(func() {
				if selectedID == 0 {
					ui.Text(c, "Select a placed asset to inspect its relationships.").TextColor(theme.TextMuted)
					return
				}
				renderRelationshipPanel(c, data, selectedID, actions, theme)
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
