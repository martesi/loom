package nativeui

import (
	"fmt"
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const (
	canvasDefaultNodeWidth  = 150.0
	canvasDefaultNodeHeight = 110.0
)

type displayedCanvasBox struct {
	item      service.ImageInfo
	layoutBox chronolayout.Box
	bounds    ui.Rect // Canvas-host coordinates, after the viewport transform.
}

func canvasWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	canvas := data.Canvas
	if canvas == nil {
		canvas = &service.CanvasData{}
	}
	displayed := displayedCanvasBoxes(canvas.Images, data.Viewport)
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		ui.Textf(c, "Canvas · %d placed · %d relationships · camera %.2f×", len(displayed), len(canvas.Relationships), data.Viewport.Zoom).
			Padding(8, 16).FontSize(12).TextColor(theme.TextMuted)
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			host := ui.Box(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Background(theme.Background).
				Role(ui.RoleRegion).Label("Canvas viewport")
			if actions.CanvasHost != nil {
				host = host.Bind(actions.CanvasHost)
			}
			host.Draw(func(p *ui.Painter, bounds ui.Rect) {
				curves := drawCanvasEdges(p, bounds, displayed, canvas.Relationships, data.Viewport, theme.Border)
				if actions.RecordCanvasCurves != nil {
					actions.RecordCanvasCurves(curves)
				}
			}).Children(func() {
				width, height := c.Size()
				if len(displayed) == 0 {
					ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "The canvas has no placed assets.").FontSize(16).TextColor(theme.TextMuted)
						ui.Text(c, "Placement is unavailable in this native preview.").FontSize(12).TextColor(theme.TextMuted)
					})
					return
				}
				zoom := float32(data.Viewport.Zoom)
				for _, box := range displayed {
					if box.bounds.X > width || box.bounds.Y > height ||
						box.bounds.X+box.bounds.W < 0 || box.bounds.Y+box.bounds.H < 0 {
						continue
					}
					item := box.item
					label := fmt.Sprintf("%s · %d", item.FileName, item.ID)
					node := ui.ButtonBase(c).Absolute().Left(box.bounds.X).Top(box.bounds.Y).
						Width(box.bounds.W).Height(box.bounds.H).Padding(12*zoom).
						Background(theme.Surface).Border(1, theme.Border).Clip().Label(label).Children(func() {
						ui.Column(c).FillWidth().MinWidth(0).Gap(6 * zoom).Children(func() {
							ui.Text(c, item.FileName).FillWidth().SingleLine().Ellipsis("…").
								FontSize(max(12*zoom, float32(1))).FontWeight(600).TextColor(theme.Text)
							ui.Textf(c, "%d × %d", item.Width, item.Height).
								FontSize(max(11*zoom, float32(1))).TextColor(theme.TextMuted)
							ui.Textf(c, "x %.0f · y %.0f", item.CanvasX, item.CanvasY).
								FontSize(max(11*zoom, float32(1))).TextColor(theme.TextMuted)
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

func displayedCanvasBoxes(images []service.ImageInfo, viewport service.Viewport) []displayedCanvasBox {
	if !validViewport(viewport) {
		return nil
	}
	boxes := make([]displayedCanvasBox, 0, len(images))
	for _, item := range images {
		if !item.Placed {
			continue
		}
		width, height := displayedCanvasSize(item)
		box := chronolayout.Box{
			ID: strconv.FormatInt(item.ID, 10), Width: width, Height: height,
			X: item.CanvasX, Y: item.CanvasY,
		}
		x := box.X*viewport.Zoom + viewport.X
		y := box.Y*viewport.Zoom + viewport.Y
		w, h := box.Width*viewport.Zoom, box.Height*viewport.Zoom
		if !finiteCanvasValue(x) || !finiteCanvasValue(y) || !finiteCanvasValue(w) || !finiteCanvasValue(h) {
			continue
		}
		bounds := ui.Rect{X: float32(x), Y: float32(y), W: float32(w), H: float32(h)}
		if !finiteCanvasBound(bounds.X) || !finiteCanvasBound(bounds.Y) ||
			!finiteCanvasBound(bounds.W) || !finiteCanvasBound(bounds.H) {
			continue
		}
		boxes = append(boxes, displayedCanvasBox{item: item, layoutBox: box, bounds: bounds})
	}
	return boxes
}

func displayedCanvasSize(item service.ImageInfo) (float64, float64) {
	width, height := item.CanvasW, item.CanvasH
	if !finiteCanvasValue(width) || width <= 0 {
		width = canvasDefaultNodeWidth
	}
	if !finiteCanvasValue(height) || height <= 0 {
		height = canvasDefaultNodeHeight
	}
	return width, height
}

func finiteCanvasValue(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func finiteCanvasBound(value float32) bool {
	return !math.IsNaN(float64(value)) && !math.IsInf(float64(value), 0)
}
