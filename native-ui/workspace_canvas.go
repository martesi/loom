package nativeui

import (
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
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

func canvasWorkspace(data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) func() {
	c := ui.Current()
	source := data.Canvas
	canvas := source
	if canvas == nil {
		canvas = &service.CanvasData{}
	}
	// The shell gives Canvas the whole window, even while overlays are open.
	// Use the current size; the viewport's handle has no bounds on first draw.
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width := c.Size().Get().Width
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
	ui.Column().Key("canvas-workspace").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		ui.Row().Key("canvas-surface").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			// MyGo buffers native files until the next frame. A drop
			// targeted at an old generation or mode must not reach this one.
			host := ui.Box().Key(struct {
				generation uint64
				mode       string
			}{actions.WorkspaceGeneration, frameMode}).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill), s.Background(canvasShellBackground(theme))).
				Role(ui.RoleRegion).Label("Canvas viewport")
			if actions.CanvasHost != nil {
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				host = host.Ref(actions.CanvasHost)
			}
			if actions.CanvasPointer != nil {
				host.Focusable().Style(s.Overflow(s.Clip))
				bindSurfaceInput(host, host, func(event surfaceInput) bool {
					return actions.CanvasPointer(event, displayed)
				})
			}
			if drawer := actions.Drawers.placement; !actions.FocusCanvas && drawer != nil {
				host.ObserveInput(func(event ui.InputEvent) { drawer.observe(event, viewport) })
				host.OnDrop(func(source canvasShelfAssetSource, _ ui.Point) { drawer.drop(source) })
			}
			if actions.CanvasNudgeMarquee && host.Focused() {
				canvasNudgeKeys(host, actions.CanvasNudge)
			}
			if actions.CanvasDrop != nil {
				host.OnFileDrop(actions.CanvasDrop)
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
					actions.RenderCanvasMenu()
				}
				if actions.RenderCanvasEdgeKeys != nil {
					// Paint the keyboard focus ring over cards where their geometry overlaps.
					defer actions.RenderCanvasEdgeKeys(host, curves)
				}
				// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
				size := c.Size().Get()
				width, height := size.Width, size.Height
				if len(displayed) == 0 {
					canvasEmptyCard(len(data.Assets) != 0, theme)
					restoreMissingAssetFocus(actions.CanvasCardFocus, host)
					return
				}
				zoom := float32(viewport.Zoom)
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
						border, bottomCorner = s.Color{}, corner
					}
					// TODO(mygo 1.0): .Left(box.bounds.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Top(box.bounds.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Width(box.bounds.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Height(box.bounds.H) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Padding(12 * zoom) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(theme.Surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Radius(corner) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					node := ui.ButtonBase().Key(item.ID).Style(s.Position(s.Absolute), s.Left(box.bounds.X), s.Top(box.bounds.Y), s.Width(box.bounds.W), s.Height(box.bounds.H), s.Padding(12*zoom), s.Background(theme.Surface), s.BorderWidth(1), s.BorderColor(border), s.Overflow(s.Clip), s.Radius(corner, corner, bottomCorner, bottomCorner)).Checked(isSelected).
						Disabled(!actions.CanvasInteractive).
						Label(label).Children(func() {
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
								canvasPosterCard(box.bounds, bitmap, promoted)
								return
							}
						}
						drawCanvasCardFallback(zoom, item.Missing, theme)
					})
					if actions.CanvasCardFocus != nil && node.Focused() {
						node.Ref(actions.CanvasCardFocus)
					}
					if item.Missing {
						node.Description("File not found on disk")
					}
					if isSelected {
						// TODO(mygo 1.0): .ZIndex is an attribute now: put s.ZIndex(…) in the element's Style, given a signal or a function of the state
						node.Style(s.ZIndex(canvasSelectedCardZ))
						canvasNudgeKeys(node, actions.CanvasNudge)
						canvasSelectionRing(item.ID, box.bounds, zoom, theme)
					}
					selectItem := func() {
						if actions.CanvasInteractive && actions.SelectAsset != nil {
							actions.SelectAsset(item.ID)
						}
					}
					bindSurfaceInput(host, node, func(event surfaceInput) bool {
						if actions.CanvasPointer != nil && actions.CanvasPointer(event, displayed) {
							return true
						}
						if !actions.CanvasInteractive || event.Kind != ui.InputPointerUp || event.Canceled ||
							event.Button != 0 || canvasAssetAt(displayed, ui.Point{X: event.X, Y: event.Y}) != item.ID {
							return false
						}
						if event.Clicks == 2 && actions.OpenLightbox != nil &&
							(actions.CanvasConnect == noCanvasConnect || actions.CanvasConnect == connectCanvasReverse) {
							actions.OpenLightbox(item.ID)
							return true
						}
						selectItem()
						return true
					})
					node.OnShortcut(0, ui.KeyEnter, selectItem).OnShortcut(0, ui.KeySpace, selectItem)
					if isSelected && !marquee && actions.CanvasResize && gesture.move == nil && !gesture.pan {
						drawCanvasResizeControls(box.bounds, zoom, theme)
					}
				}
				restoreMissingAssetFocus(actions.CanvasCardFocus, host)
				if marquee {
					box := gesture.rect()
					// TODO(mygo 1.0): .Left(box.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Top(box.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Width(box.W) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Height(box.H) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(theme.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Position(s.Absolute), s.Left(box.X), s.Top(box.Y), s.Width(box.W), s.Height(box.H), s.ZIndex(canvasSelectedCardZ+1), s.BorderWidth(1), s.BorderColor(theme.Accent))
				}
			})

		})
	})
	return func() {
		if actions.FocusCanvas {
			return
		}
		if actions.Drawers.assetsVisible && actions.Drawers.renderAssets != nil {
			renderCanvasDrawerOverlay(false, actions.Drawers.assetsWidth,
				func() { actions.Drawers.renderAssets(data, actions, theme) })
		}
		if actions.Drawers.renderInspector != nil {
			renderCanvasDrawerOverlay(true, actions.Drawers.inspectorWidth, func() {
				actions.Drawers.renderInspector(selectedEdges)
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

func canvasSelectionRing(id int64, bounds ui.Rect, zoom float32, theme *ui.Theme) {
	offset := 4 * zoom
	// TODO(mygo 1.0): .Left(bounds.X - offset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(bounds.Y - offset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Width(bounds.W + 2*offset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Height(bounds.H + 2*offset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Key(struct{ selectedID int64 }{id}).Style(s.Position(s.Absolute), s.ZIndex(canvasSelectedCardZ), s.Left(bounds.X-offset), s.Top(bounds.Y-offset), s.Width(bounds.W+2*offset), s.Height(bounds.H+2*offset)).IgnoreInput(true).
		Draw(func(p *ui.Painter, ring ui.Rect) {
			radius := min(12*zoom, ring.W/2, ring.H/2)
			p.Border(ring, s.RGB(0, 103, 198), 2*zoom, radius)
			inner := ui.Rect{X: ring.X + 2*zoom, Y: ring.Y + 2*zoom, W: ring.W - 4*zoom, H: ring.H - 4*zoom}
			p.Border(inner, canvasShellBackground(theme), 2*zoom, max(0, radius-2*zoom))
		})
}

func drawCanvasCardFallback(zoom float32, missing bool, theme *ui.Theme) {
	ui.Box().Key("canvas-placeholder").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
		light, shade := s.RGB(237, 235, 233), s.RGB(225, 223, 221)
		if missing {
			// Wails grays the media and badge, but keeps the danger outline.
			light, shade = s.RGB(236, 236, 236), s.RGB(225, 225, 225)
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
		ui.Box().Key("canvas-file-missing").Style(s.Position(s.Absolute), s.Top(6*zoom), s.Right(6*zoom), s.Width(size), s.Height(size), s.Radius(size/2), s.Background(s.RGB(91, 91, 91)), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).
			Role(ui.RoleImage).Label("File not found on disk").Children(func() {
			ui.Text("!").Style(s.FontSize(max(1, 11*zoom)), s.FontWeight(700), s.TextColor(s.RGB(255, 255, 255)))
		})
	}
}
