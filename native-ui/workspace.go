package nativeui

import (
	"fmt"
	"math"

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
	if filter == availabilityMissingActive {
		return "Missing active assets"
	}
	return "All active assets"
}

func (filter assetAvailabilityFilter) valid() bool { return filter <= availabilityMissingActive }

func (filter assetAvailabilityFilter) matches(asset service.LibraryRow) bool {
	return filter != availabilityMissingActive || asset.Missing
}

func parseAssetAvailabilityFilter(label string) (assetAvailabilityFilter, bool) {
	switch label {
	case "All active assets":
		return availabilityAllActive, true
	case "Missing active assets":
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

type WorkspaceData struct {
	Repository repoapp.Repository
	Assets     []service.LibraryRow
	Canvas     *service.CanvasData
	Viewport   service.Viewport
	relations  relationshipIndex
}

// LoadWorkspace uses Loom's existing SQLite-backed repository services. It
// discovers assets and reads canvas state without fabricating rows. Loading is
// not database-read-only: LoadCanvas may register files, fill missing image
// dimensions, and purge expired trash.
func LoadWorkspace(repository repoapp.Repository) (*WorkspaceData, error) {
	images := &service.ImageService{}
	canvas, err := images.LoadCanvas(repository.Path)
	if err != nil {
		return nil, fmt.Errorf("load canvas: %w", err)
	}
	assets, err := (&service.LibraryService{}).ListImages(repository.Path, service.LibraryQuery{Status: "active"})
	if err != nil {
		return nil, fmt.Errorf("load assets: %w", err)
	}
	viewport, err := images.GetViewport(repository.Path)
	if err != nil {
		return nil, fmt.Errorf("load canvas camera: %w", err)
	}
	if viewport == nil || !validViewport(*viewport) {
		viewport = &service.Viewport{Zoom: 1}
	}
	data := &WorkspaceData{Repository: repository, Assets: assets, Canvas: canvas, Viewport: *viewport}
	data.relations = buildRelationshipIndex(canvas, assets)
	return data, nil
}

func validViewport(viewport service.Viewport) bool {
	return !math.IsNaN(viewport.X) && !math.IsInf(viewport.X, 0) &&
		!math.IsNaN(viewport.Y) && !math.IsInf(viewport.Y, 0) &&
		!math.IsNaN(viewport.Zoom) && !math.IsInf(viewport.Zoom, 0) && viewport.Zoom > 0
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
			ui.Textf(c, "%d assets", len(data.Assets)).FontSize(12).TextColor(theme.TextMuted)
		})
		ui.Row(c).FillWidth().Padding(8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Assets").Clicked() && actions.SetPage != nil {
				actions.SetPage(assetsPage)
			}
			if ui.Button(c, "Canvas").Clicked() && actions.SetPage != nil {
				actions.SetPage(canvasPage)
			}
			ui.Spacer(c).Grow(1)
			if page == canvasPage {
				cameraControls(c, data.Viewport, actions, theme)
			}
		})
		if errorText != "" {
			ui.Text(c, errorText).Padding(10, 16).TextColor(theme.Danger)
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
	PairingFilter          assetPairingFilter
	SetPairingFilter       func(assetPairingFilter)
	AvailabilityFilter     assetAvailabilityFilter
	SetAvailabilityFilter  func(assetAvailabilityFilter)
	TagFilterKey           int
	TagFilterCatalog       assetTagFilterCatalog
	SetTagFilter           func(int)
	ClearAssetFilters      func()
	ChangeCamera           func(service.Viewport)
	Repositories           []repoapp.Repository
	SelectRepository       func(string)
	OpenRecentRepositories func()
	AssetSort              assetSortOrder
	AssetOrder             []int
	AssetDetailsScroll     *ui.ScrollState
	CanvasRelScroll        *ui.ScrollState
	UndatedAssetCount      bool
	SetAssetSort           func(assetSortOrder)
	NavigateAsset          func(int64)
	FilterNotice           string
}

func assetsWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme, preview previewPane) {
	var selected *service.LibraryRow
	visibleCount := 0
	for i := range data.Assets {
		if actions.PairingFilter.matches(data.Assets[i]) && actions.AvailabilityFilter.matches(data.Assets[i]) &&
			actions.TagFilterCatalog.matches(data.Assets[i], actions.TagFilterKey) {
			visibleCount++
		}
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		ui.Scroll(c).Width(280).MinHeight(0).FillHeight().Padding(8).
			Role(ui.RoleRegion).Label("Asset list").Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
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
					value := actions.AvailabilityFilter.label()
					control := ui.Select(c, &value, []string{"All active assets", "Missing active assets"}).
						Label("Source availability").HasPopup(ui.PopupListBox)
					if control.Changed() {
						if filter, ok := parseAssetAvailabilityFilter(value); ok {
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
				ui.Text(c, actions.TagFilterCatalog.notice()).FontSize(11).TextColor(theme.TextMuted)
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
				ui.Textf(c, "%d shown of %d active", visibleCount, len(data.Assets)).
					FontSize(11).TextColor(theme.TextMuted)
				if visibleCount == 0 && len(data.Assets) == 0 {
					ui.Text(c, "No image assets in this repository.").Padding(12).TextColor(theme.TextMuted)
				} else if visibleCount == 0 {
					message := "No active assets match these filters."
					if actions.AvailabilityFilter == availabilityMissingActive &&
						actions.TagFilterKey == 0 && actions.PairingFilter == pairingAll {
						message = "No missing active assets in this repository."
					} else if actions.AvailabilityFilter == availabilityAllActive &&
						actions.TagFilterKey != 0 && actions.PairingFilter == pairingAll {
						message = "No active assets carry this tag."
					} else if actions.AvailabilityFilter == availabilityAllActive &&
						actions.TagFilterKey == 0 && actions.PairingFilter == pairingPaired {
						message = "No paired assets in this repository."
					} else if actions.AvailabilityFilter == availabilityAllActive &&
						actions.TagFilterKey == 0 && actions.PairingFilter == pairingUnpaired {
						message = "No unpaired assets in this repository."
					}
					ui.Text(c, message).Padding(12).TextColor(theme.TextMuted)
				}
				for position := 0; position < len(data.Assets); position++ {
					i := position
					if len(actions.AssetOrder) == len(data.Assets) {
						i = actions.AssetOrder[position]
					}
					asset := data.Assets[i]
					if !actions.PairingFilter.matches(asset) || !actions.AvailabilityFilter.matches(asset) ||
						!actions.TagFilterCatalog.matches(asset, actions.TagFilterKey) {
						continue
					}
					if asset.ID == selectedID {
						selected = &data.Assets[i]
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
			ui.Box(c).Grow(1).MinWidth(0).MinHeight(0).Background(theme.Background).Children(func() {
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

func cameraControls(c *ui.Context, viewport service.Viewport, actions workspaceActions, theme *ui.Theme) {
	controls := []struct {
		label string
		shift float64
	}{
		{label: "←", shift: 120}, {label: "→", shift: -120}, {label: "↑", shift: 0}, {label: "↓", shift: 0},
	}
	for i, control := range controls {
		if ui.Button(c, control.label).Clicked() && actions.ChangeCamera != nil {
			next := viewport
			switch i {
			case 0:
				next.X += control.shift
			case 1:
				next.X += control.shift
			case 2:
				next.Y += 120
			case 3:
				next.Y -= 120
			}
			actions.ChangeCamera(next)
		}
	}
	for _, control := range []struct {
		label  string
		factor float64
	}{{"−", 1 / 1.2}, {"+", 1.2}} {
		if ui.Button(c, control.label).Clicked() && actions.ChangeCamera != nil {
			width, height := c.Size()
			next := zoomViewport(viewport, control.factor, width, height)
			actions.ChangeCamera(next)
		}
	}
	if ui.Button(c, "Reset camera").Clicked() && actions.ChangeCamera != nil {
		actions.ChangeCamera(service.Viewport{Zoom: 1})
	}
	ui.Textf(c, "%.0f%%", viewport.Zoom*100).FontSize(11).TextColor(theme.TextMuted)
	ui.Text(c, "Temporary view · not saved").FontSize(11).TextColor(theme.TextMuted)
}

func zoomViewport(viewport service.Viewport, factor float64, width, height float32) service.Viewport {
	zoom := max(0.1, min(4.0, viewport.Zoom*factor))
	cx, cy := float64(width)/2, float64(height)/2
	viewport.X = cx - (cx-viewport.X)*zoom/viewport.Zoom
	viewport.Y = cy - (cy-viewport.Y)*zoom/viewport.Zoom
	viewport.Zoom = zoom
	return viewport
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
