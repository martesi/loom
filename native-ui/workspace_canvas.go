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
)

type displayedCanvasBox struct {
	item      service.ImageInfo
	layoutBox chronolayout.Box
	bounds    ui.Rect // Canvas-host coordinates, after the viewport transform.
}

func canvasWorkspace(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	source := data.Canvas
	canvas := source
	if canvas == nil {
		canvas = &service.CanvasData{}
	}
	fallbackWidth := 0.0
	if actions.CanvasHost != nil && validViewport(data.Viewport) {
		fallbackWidth = float64(actions.CanvasHost.Bounds(c).W) / data.Viewport.Zoom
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
	ui.Column(c.Key("canvas-workspace")).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		if !actions.FocusCanvas {
			ui.Textf(c, "Canvas · %d visible · %d relationships · camera %.2f×", len(displayed), len(canvas.Relationships), viewport.Zoom).
				Padding(8, 16).FontSize(12).TextColor(theme.TextMuted)
		}
		ui.Row(c.Key("canvas-surface")).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
			if !actions.FocusCanvas && actions.Drawers.assetsVisible && !actions.Drawers.assetsFloating && actions.Drawers.renderAssets != nil {
				actions.Drawers.renderAssets(c, data, actions, theme)
			}
			// MyGo buffers native files until the next frame. A drop
			// targeted at an old generation or mode must not reach this one.
			host := ui.Box(c.Key(struct {
				generation uint64
				mode       string
			}{actions.WorkspaceGeneration, frameMode})).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Background(theme.Background).
				Role(ui.RoleRegion).Label("Canvas viewport")
			if actions.CanvasHost != nil {
				host = host.Bind(actions.CanvasHost)
			}
			if actions.CanvasPointer != nil {
				host = host.Focusable().Clip().HandleInput(func(event ui.InputEvent) bool {
					return actions.CanvasPointer(event, displayed)
				})
			}
			if shelf, drawer := actions.CanvasAssetsShelf, actions.Drawers.placement; !actions.FocusCanvas && (shelf != nil || drawer != nil) {
				host.ObserveInput(func(event ui.InputEvent) {
					if shelf != nil {
						shelf.observe(event, viewport)
					}
					if drawer != nil {
						drawer.observe(event, viewport)
					}
				})
				source, _ := ui.Drop[canvasShelfAssetSource](host)
				if shelf != nil {
					shelf.drop(source)
				}
				if drawer != nil {
					drawer.drop(source)
				}
			}
			if actions.CanvasDrop != nil {
				if files := host.DroppedFiles(); len(files) != 0 {
					actions.CanvasDrop(c, files)
				}
			}
			var paintedPromotions []canvasPosterProjection
			host.Draw(func(p *ui.Painter, bounds ui.Rect) {
				if actions.SetCanvasPosters != nil {
					keys := visibleCanvasPosterKeys(displayed, bounds.W, bounds.H, primary)
					paintedPromotions = nil
					if !gesture.pan && gesture.move == nil && gesture.resize == nil && !marquee {
						paintedPromotions = projectedCanvasPosters(displayed, keys, primary, viewport, bounds, p.Scale(), frameMode)
					}
					actions.SetCanvasPosters(p, source, keys, paintedPromotions)
				}
				drawCanvasEdges(p, bounds, curves, selectedEdges, theme)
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
					ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						loose := placedLooseCanvasCount(canvas.Images, canvas.Relationships)
						if normalizeCanvasMode(data.Mode) == string(workspaceToolbarView) && loose > 0 {
							ui.Textf(c, "View hides %d placed loose assets.", loose).FontSize(16).TextColor(theme.TextMuted)
							ui.Text(c, "Switch to Edit to view loose assets.").FontSize(12).TextColor(theme.TextMuted)
						} else if normalizeCanvasMode(data.Mode) == string(workspaceToolbarEdit) {
							ui.Text(c, "The Edit canvas has no assets to display.").FontSize(16).TextColor(theme.TextMuted)
							ui.Text(c, "Linked assets and staged loose assets appear here.").FontSize(12).TextColor(theme.TextMuted)
						} else {
							ui.Text(c, "The View canvas has no linked assets.").FontSize(16).TextColor(theme.TextMuted)
							ui.Text(c, "Linked assets appear here when relationships exist.").FontSize(12).TextColor(theme.TextMuted)
						}
					})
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
					isSelected := item.ID == primary || slices.Contains(selected, item.ID)
					node := ui.ButtonBase(c.Key(item.ID)).Absolute().Left(box.bounds.X).Top(box.bounds.Y).Checked(isSelected).
						Disabled(!actions.CanvasInteractive).
						Width(box.bounds.W).Height(box.bounds.H).Padding(12*zoom).
						Background(theme.Surface).Border(1, theme.Border).Clip().Label(label).Children(func() {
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
						ui.Column(c).FillWidth().MinWidth(0).Gap(6 * zoom).Children(func() {
							ui.Text(c, item.FileName).FillWidth().SingleLine().Ellipsis("…").
								FontSize(max(12*zoom, float32(1))).FontWeight(600).TextColor(theme.Text)
							if item.Missing {
								ui.Text(c, "Missing source").FontSize(max(11*zoom, float32(1))).TextColor(theme.Danger)
							} else {
								ui.Textf(c, "%d × %d", item.Width, item.Height).
									FontSize(max(11*zoom, float32(1))).TextColor(theme.TextMuted)
							}
							ui.Textf(c, "x %.0f · y %.0f", box.layoutBox.X, box.layoutBox.Y).
								FontSize(max(11*zoom, float32(1))).TextColor(theme.TextMuted)
						})
					})
					if actions.CanvasCardFocus != nil && node.Focused() {
						node.Bind(actions.CanvasCardFocus)
					}
					if item.Missing {
						node.Description("Missing source")
					}
					if isSelected {
						node.Border(1, theme.Accent)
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
					ui.Box(c).Absolute().Left(box.X).Top(box.Y).Width(box.W).Height(box.H).Border(1, theme.Accent)
				}
			})
			if actions.FocusCanvas {
				return
			}
			ui.Column(c).Width(canvasInspectorDrawerWidth).MinHeight(0).FillHeight().Children(func() {
				if actions.Drawers.renderInspector != nil {
					actions.Drawers.renderInspector(c)
				}
				renderCanvasRelationships(c, canvas, data, selectedID, actions, theme, displayed, selectedEdges)
			})
			if actions.Drawers.assetsVisible && actions.Drawers.assetsFloating && actions.Drawers.renderAssets != nil {
				ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(canvasAssetsDrawerWidth).
					Children(func() { actions.Drawers.renderAssets(c, data, actions, theme) })
			}
			if shelf := actions.CanvasAssetsShelf; shelf != nil {
				renderCanvasAssetsShelf(c, data.Assets, shelf, theme)
			}
		})
	})
}

func renderCanvasRelationships(c *ui.Context, canvas *service.CanvasData, data *WorkspaceData, selectedID int64,
	actions workspaceActions, theme *ui.Theme, displayed []displayedCanvasBox, selectedEdges []int64,
) {
	relationships := ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Padding(12).Background(theme.Surface)
	if actions.CanvasRelScroll != nil {
		relationships = relationships.TrackScroll(actions.CanvasRelScroll)
	}
	relationships.Role(ui.RoleRegion).Label("Canvas relationships").Children(func() {
		edges := selectedCanvasRelationships(canvas, selectedEdges)
		switch len(edges) {
		case 0:
		case 1:
			renderSelectedCanvasEdge(c, edges[0], displayed, actions.NavigateCanvasEdge, actions.EditCanvasEdge)
			return
		default:
			renderSelectedCanvasEdges(c, edges, displayed)
			return
		}
		if selectedID == 0 {
			ui.Text(c, "Select an asset or a relationship.").TextColor(theme.TextMuted)
			return
		}
		renderRelationshipPanel(c, data, selectedID, actions, theme)
	})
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
