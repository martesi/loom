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

type WorkspaceData struct {
	Repository repoapp.Repository
	Assets     []service.LibraryRow
	Canvas     *service.CanvasData
	Viewport   service.Viewport
}

// LoadWorkspace uses Loom's existing SQLite-backed repository services. It
// discovers assets and reads the saved canvas state without fabricating rows.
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
	return &WorkspaceData{Repository: repository, Assets: assets, Canvas: canvas, Viewport: *viewport}, nil
}

func validViewport(viewport service.Viewport) bool {
	return !math.IsNaN(viewport.X) && !math.IsInf(viewport.X, 0) &&
		!math.IsNaN(viewport.Y) && !math.IsInf(viewport.Y, 0) &&
		!math.IsNaN(viewport.Zoom) && !math.IsInf(viewport.Zoom, 0) && viewport.Zoom > 0
}

func workspaceView(c *ui.Context, data *WorkspaceData, page workspacePage, selectedID int64, errorText, noticeText string, loading bool, actions workspaceActions) {
	theme := c.Theme()
	ui.Column(c).Fill().Background(theme.Background).Children(func() {
		ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Recent").Clicked() && actions.Back != nil {
				actions.Back()
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, data.Repository.Name).FontSize(16).FontWeight(650).TextColor(theme.Text).SingleLine()
				ui.Text(c, data.Repository.Path).FontSize(11).TextColor(theme.TextMuted).SingleLine().TruncateMiddle()
			})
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
				if selected := unplacedAsset(data.Assets, selectedID); selected != nil && actions.PlaceAsset != nil {
					if ui.Button(c, "Add selected to Canvas").Clicked() {
						actions.PlaceAsset(selected.ID)
					}
				}
			}
		})
		if errorText != "" {
			ui.Text(c, errorText).Padding(10, 16).TextColor(theme.Danger)
		}
		if noticeText != "" {
			ui.Text(c, noticeText).Padding(10, 16).TextColor(theme.TextMuted)
		}
		if loading {
			ui.Text(c, "Loading repository data…").Padding(10, 16).TextColor(theme.TextMuted)
		}
		if page == canvasPage {
			canvasWorkspace(c, data, selectedID, actions, theme)
		} else {
			assetsWorkspace(c, data, selectedID, actions, theme)
		}
	})
}

type workspaceActions struct {
	Back         func()
	SetPage      func(workspacePage)
	SelectAsset  func(int64)
	PlaceAsset   func(int64)
	ChangeCamera func(service.Viewport)
	CanvasBounds func(float32, float32)
	CanvasRef    *ui.Handle
}

func assetsWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	var selected *service.LibraryRow
	ui.Row(c).Fill().Children(func() {
		ui.Scroll(c).Width(280).FillHeight().Padding(8).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				if len(data.Assets) == 0 {
					ui.Text(c, "No image assets in this repository.").Padding(12).TextColor(theme.TextMuted)
				}
				for i := range data.Assets {
					asset := data.Assets[i]
					if asset.ID == selectedID {
						selected = &data.Assets[i]
					}
					label := fmt.Sprintf("%s · %d", asset.FileName, asset.ID)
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
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Padding(20).Gap(12).Background(theme.Surface).Children(func() {
			if selected == nil {
				ui.Text(c, "Select an asset to inspect its repository record.").TextColor(theme.TextMuted)
				return
			}
			ui.Text(c, selected.FileName).FontSize(20).FontWeight(650).TextColor(theme.Text)
			ui.Text(c, selected.FilePath).SingleLine().TruncateMiddle().FontSize(12).TextColor(theme.TextMuted)
			ui.Textf(c, "Image %d · %d × %d", selected.ID, selected.Width, selected.Height).FontSize(13).TextColor(theme.Text)
			ui.Text(c, fmt.Sprintf("Tags: %s", joinTags(selected.Tags))).FontSize(12).TextColor(theme.TextMuted)
			if selected.PromptText != "" {
				ui.Text(c, "Prompt").FontWeight(600).TextColor(theme.Text)
				ui.Text(c, selected.PromptText).FontSize(12).TextColor(theme.TextMuted)
			}
			if selected.Missing {
				ui.Text(c, "The source file is missing from disk.").TextColor(theme.Danger)
			}
			if !selected.Placed {
				if ui.Button(c, "Open Canvas to place").Clicked() && actions.SetPage != nil {
					actions.SetPage(canvasPage)
				}
			} else {
				ui.Text(c, "This asset is already on the canvas.").TextColor(theme.TextMuted)
			}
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
	ui.Column(c).Fill().MinWidth(0).Children(func() {
		ui.Textf(c, "Canvas · %d placed · %d relationships · camera %.2f×", placed, len(data.Canvas.Relationships), data.Viewport.Zoom).
			Padding(8, 16).FontSize(12).TextColor(theme.TextMuted)
		canvasBox := ui.Box(c).Grow(1).MinWidth(0).Background(theme.Background)
		if actions.CanvasRef != nil {
			canvasBox = canvasBox.Bind(actions.CanvasRef)
		}
		canvasBox.Children(func() {
			width, height := c.Size()
			if actions.CanvasRef != nil {
				bounds := actions.CanvasRef.Bounds(c)
				width, height = bounds.W, bounds.H
				if actions.CanvasBounds != nil {
					actions.CanvasBounds(width, height)
				}
			}
			if placed == 0 {
				ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "The canvas has no placed assets.").FontSize(16).TextColor(theme.TextMuted)
					ui.Text(c, "Add an asset from the Assets tab to place it.").FontSize(12).TextColor(theme.TextMuted)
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
	})
}

func unplacedAsset(assets []service.LibraryRow, id int64) *service.LibraryRow {
	for i := range assets {
		if assets[i].ID == id && !assets[i].Placed && !assets[i].Missing {
			return &assets[i]
		}
	}
	return nil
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
