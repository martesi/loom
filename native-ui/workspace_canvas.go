package nativeui

import (
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const (
	canvasDefaultNodeWidth  = 150.0
	canvasDefaultNodeHeight = 110.0
	canvasSelectedCardZ     = 1
)

type displayedCanvasBox struct {
	item      service.ImageInfo
	layoutBox chronolayout.Box
	bounds    ui.Rect // Canvas-host coordinates, after the viewport transform.
	selected  bool    // The selection painted in this frame, not live selection at input time.
	staged    bool    // Registered media staged for this Edit session without saved coordinates.
}

func canvasWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) func() {
	source := data.Canvas
	canvas := source
	if canvas == nil {
		canvas = &service.CanvasData{}
	}
	// The shell gives Canvas the whole window, even while overlays are open.
	// Use the current size; the viewport's handle has no bounds on first draw.
	width, _ := c.Size()
	fallbackWidth := 0.0
	if validViewport(data.Viewport) {
		fallbackWidth = float64(width) / data.Viewport.Zoom
	}
	layoutWidth := workspaceCanvasLayoutWidth(data, fallbackWidth)
	groupSpacing := workspaceCanvasGroupSpacing(data)
	viewport := actions.CanvasGesture.displayedViewport(data.Viewport)
	frameMode := data.Mode
	displayed := displayCanvasWorld(data.canvasWorldBoxes(frameMode, layoutWidth, groupSpacing), viewport)
	gesture := actions.CanvasGesture
	gesture.previewCanvasMove(displayed)
	gesture.previewCanvasResize(displayed)
	curves := canvasDrawnCurves(ui.Rect{}, displayed, canvas.Relationships, viewport)
	marquee := gesture.scope.workspace != nil && !gesture.pan && gesture.marqueeStarted()
	primary, selected := selectedID, actions.SelectedCanvasIDs
	selectedEdges := actions.SelectedCanvasEdges
	if marquee {
		primary, selected = 0, gesture.marqueeSelection(displayed)
		selectedEdges = nil
	}
	posterPrimary, paintedEdges := primary, selectedEdges
	if !marquee && actions.Drawers.assetsOwnSelection {
		primary, selected, paintedEdges = 0, nil, nil
	}
	for i := range displayed {
		id := displayed[i].item.ID
		displayed[i].selected = id == primary || slices.Contains(selected, id)
	}
	ui.Column(c.Key("canvas-workspace")).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		ui.Row(c.Key("canvas-surface")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			// MyGo buffers native files until the next frame. A drop
			// targeted at an old generation or mode must not reach this one.
			host := ui.Box(c.Key(struct {
				generation uint64
				mode       string
			}{actions.WorkspaceGeneration, frameMode})).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Background(canvasShellBackground(theme)).
				Role(ui.RoleRegion).Label("Canvas viewport")
			if actions.CanvasHost != nil {
				host = host.Bind(actions.CanvasHost)
			}
			if actions.CanvasPointer != nil {
				host = host.Focusable().Clip().HandleInput(func(event ui.InputEvent) bool {
					return actions.CanvasPointer(event, displayed)
				})
			}
			if drawer := actions.Drawers.placement; !actions.FocusCanvas && drawer != nil {
				host.ObserveInput(func(event ui.InputEvent) { drawer.observe(event, viewport) })
				source, _ := ui.Drop[canvasShelfAssetSource](host)
				drawer.drop(source)
			}
			if actions.CanvasNudgeMarquee && host.Focused() {
				canvasNudgeKeys(host, actions.CanvasNudge)
			}
			if actions.CanvasDrop != nil {
				if files := host.DroppedFiles(); len(files) != 0 {
					actions.CanvasDrop(c, files)
				}
			}
			var paintedPromotions []canvasPosterProjection
			host.Draw(func(p *ui.Painter, bounds ui.Rect) {
				drawCanvasPaper(p, bounds, viewport, theme.Dark)
				if actions.SetCanvasPosters != nil {
					keys := visibleCanvasPosterKeys(displayed, bounds.W, bounds.H, posterPrimary, data.restoredCanvasPoseForMode(frameMode).edit)
					paintedPromotions = nil
					if !gesture.pan && gesture.move == nil && gesture.resize == nil && !marquee {
						paintedPromotions = projectedCanvasPosters(displayed, keys, posterPrimary, viewport, bounds, p.Scale(), frameMode)
					}
					actions.SetCanvasPosters(p, source, keys, paintedPromotions)
				}
				drawCanvasEdges(p, bounds, curves, paintedEdges, float32(viewport.Zoom), theme)
				if actions.ObserveCanvasCurves != nil {
					recorded := make([]canvasDrawnCurve, len(curves))
					for i, curve := range curves {
						recorded[i] = offsetCanvasCurve(curve, bounds)
					}
					actions.ObserveCanvasCurves(recorded)
				}
			}).DrawOver(func(p *ui.Painter, bounds ui.Rect) {
				drawCanvasLinkPreview(p, bounds, gesture, theme)
			}).Children(func() {
				if actions.RenderCanvasMenu != nil {
					actions.RenderCanvasMenu(c)
				}
				if actions.RenderCanvasEdgeKeys != nil {
					// Paint the keyboard focus ring over cards where their geometry overlaps.
					defer actions.RenderCanvasEdgeKeys(c, host, curves)
				}
				width, height := c.Size()
				if len(displayed) == 0 {
					canvasEmptyCard(c, len(data.Assets) != 0, theme)
					restoreMissingAssetFocus(c, actions.CanvasCardFocus, host)
					return
				}
				zoom := float32(viewport.Zoom)
				for _, box := range displayed {
					if box.bounds.X > width || box.bounds.Y > height ||
						box.bounds.X+box.bounds.W < 0 || box.bounds.Y+box.bounds.H < 0 {
						continue
					}
					item := box.item
					label := fmt.Sprintf("%s · %d", item.FileName, item.ID)
					isSelected := box.selected
					corner := min(8*zoom, box.bounds.W/2, box.bounds.H/2)
					border, bottomCorner := theme.Border, float32(0)
					if item.Missing {
						border, bottomCorner = ui.Color{}, corner
					}
					node := ui.ButtonBase(c.Key(item.ID)).Absolute().Left(box.bounds.X).Top(box.bounds.Y).Checked(isSelected).
						Disabled(!actions.CanvasInteractive).
						Width(box.bounds.W).Height(box.bounds.H).Padding(12*zoom).
						Background(theme.Surface).Border(1, border).Radius(corner, corner, bottomCorner, bottomCorner).Clip().Label(label).Children(func() {
						if !item.Missing && actions.CanvasPoster != nil {
							if bitmap := actions.CanvasPoster(posterKey(item)); bitmap != nil {
								var promoted func(*ui.Painter) *ui.Bitmap
								if actions.CanvasPromotedPoster != nil {
									promoted = func(p *ui.Painter) *ui.Bitmap {
										key := posterKey(item)
										for _, projection := range paintedPromotions {
											if projection.key == key {
												return actions.CanvasPromotedPoster(p, source, projection)
											}
										}
										return nil
									}
								}
								canvasPosterCard(c, box.bounds, bitmap, promoted)
								return
							}
						}
						drawCanvasCardFallback(c, zoom, item.Missing, theme)
					})
					if actions.CanvasCardFocus != nil && node.Focused() {
						node.Bind(actions.CanvasCardFocus)
					}
					if item.Missing {
						node.Description("File not found on disk")
					}
					if isSelected {
						node.ZIndex(canvasSelectedCardZ)
						canvasNudgeKeys(node, actions.CanvasNudge)
						canvasSelectionRing(c, item.ID, box.bounds, zoom, theme)
					}
					if node.DoubleClicked() && actions.CanvasInteractive && actions.OpenLightbox != nil &&
						(actions.CanvasConnect == noCanvasConnect || actions.CanvasConnect == connectCanvasReverse) {
						actions.OpenLightbox(item.ID)
					}
					if node.Clicked() && actions.CanvasInteractive && actions.SelectAsset != nil {
						actions.SelectAsset(item.ID)
					}
					if isSelected && !marquee && actions.CanvasResize && gesture.move == nil && !gesture.pan {
						drawCanvasResizeControls(c, box.bounds, zoom, theme)
					}
				}
				restoreMissingAssetFocus(c, actions.CanvasCardFocus, host)
				if marquee {
					box := gesture.rect()
					ui.Box(c).Absolute().Left(box.X).Top(box.Y).Width(box.W).Height(box.H).
						ZIndex(canvasSelectedCardZ+1).Border(1, theme.Accent)
				}
			})

		})
	})
	return func() {
		if actions.FocusCanvas {
			return
		}
		if actions.Drawers.assetsVisible && actions.Drawers.renderAssets != nil {
			renderCanvasDrawerOverlay(c, false, actions.Drawers.assetsWidth,
				func() { actions.Drawers.renderAssets(c, data, actions, theme) })
		}
		if actions.Drawers.renderInspector != nil {
			renderCanvasDrawerOverlay(c, true, actions.Drawers.inspectorWidth, func() {
				actions.Drawers.renderInspector(c, selectedEdges)
			})
		}
	}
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

func canvasSelectionRing(c *ui.Context, id int64, bounds ui.Rect, zoom float32, theme *ui.Theme) {
	offset := 4 * zoom
	ui.Box(c.Key(struct{ selectedID int64 }{id})).Absolute().IgnoreInput(true).ZIndex(canvasSelectedCardZ).
		Left(bounds.X - offset).Top(bounds.Y - offset).Width(bounds.W + 2*offset).Height(bounds.H + 2*offset).
		Draw(func(p *ui.Painter, ring ui.Rect) {
			radius := min(12*zoom, ring.W/2, ring.H/2)
			p.Stroke(ring, ui.RGB(0, 103, 198), radius, 2*zoom)
			inner := ui.Rect{X: ring.X + 2*zoom, Y: ring.Y + 2*zoom, W: ring.W - 4*zoom, H: ring.H - 4*zoom}
			p.Stroke(inner, canvasShellBackground(theme), max(0, radius-2*zoom), 2*zoom)
		})
}

func drawCanvasCardFallback(c *ui.Context, zoom float32, missing bool, theme *ui.Theme) {
	ui.Box(c.Key("canvas-placeholder")).Absolute().Fill().IgnoreInput(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
		light, shade := ui.RGB(237, 235, 233), ui.RGB(225, 223, 221)
		if missing {
			// Wails grays the media and badge, but keeps the danger outline.
			light, shade = ui.RGB(236, 236, 236), ui.RGB(225, 225, 225)
		}
		p.Fill(bounds, light, 0)
		if zoom >= .2 {
			// Bound stripe work for very large cards. Wails uses 10 px bands.
			step := max(4, 20*math.Sqrt2*zoom, (bounds.W+bounds.H)/96)
			width := step / (2 * math.Sqrt2)
			p.Clip(bounds, 0, func() {
				for x := bounds.X - bounds.H - step/4; x < bounds.X+bounds.W+step; x += step {
					p.StrokePolyline([][2]float32{
						{x - width, bounds.Y - width},
						{x + bounds.H + width, bounds.Y + bounds.H + width},
					}, width, shade)
				}
			})
		}
		if missing {
			p.StrokeDashed(bounds, theme.Danger, min(8*zoom, bounds.W/2, bounds.H/2), max(1, 1.5*zoom))
		}
	})
	if missing {
		size := max(1, 18*zoom)
		ui.Box(c.Key("canvas-file-missing")).Absolute().Top(6*zoom).Right(6*zoom).Size(size, size).
			Radius(size / 2).Background(ui.RGB(91, 91, 91)).IgnoreInput(true).
			Role(ui.RoleImage).Label("File not found on disk").Center().Children(func() {
			ui.Text(c, "!").FontSize(max(1, 11*zoom)).FontWeight(700).TextColor(ui.RGB(255, 255, 255))
		})
	}
}
