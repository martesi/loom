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

type canvasFrameState struct {
	dock                    canvasDockState
	poseRevision            uint64
	canvas                  *service.CanvasData
	viewport                service.Viewport
	gesture                 canvasPointerGesture
	pendingMove             *canvasPointerGesture
	primary                 int64
	selected, selectedEdges []int64
	assetsOwnSelection      bool
	moveReady, groupGrab    bool
	modeStartBlocked        bool
}

func (d *Desktop) canvasFrameOnUI() canvasFrameState {
	if d.workspace == nil || d.page != canvasPage {
		return canvasFrameState{}
	}
	// Keep the released pose until the same Canvas command settles, without
	// carrying forward the gesture (capture, selection, cursor or marquee).
	pendingMove := d.pendingCanvasMove
	if pendingMove != nil {
		scope := pendingMove.scope
		if scope.workspace != d.workspace || scope.canvas != d.workspace.Canvas ||
			scope.generation != d.generation || scope.mode != d.workspace.Mode {
			pendingMove = nil
		}
	}
	scope := d.canvasPointerScopeOnUI()
	moveReady := d.canvasGeometryReadyOnUI(scope)
	return canvasFrameState{dock: d.canvasDockStateOnUI(), poseRevision: d.canvasPoseRevision, canvas: d.workspace.Canvas,
		moveReady: moveReady, groupGrab: moveReady && !d.canvasSelectionUsesAssetsOnUI() && d.canvasMarqueeCurrentOnUI(scope),
		viewport: d.workspace.Viewport, gesture: d.canvasPointer, pendingMove: pendingMove,
		primary: d.selectedID, selected: slices.Clone(d.selectedCanvasIDs), selectedEdges: slices.Clone(d.selectedCanvasEdges),
		assetsOwnSelection: d.inspectorUsesAssetsSelectionOnUI(),
		modeStartBlocked:   d.canvasModeChangeStartBlockedOnUI(),
	}
}

type canvasFrame struct {
	source             *service.CanvasData
	viewport           service.Viewport
	gesture            canvasPointerGesture
	primary            int64
	selectedEdges      []int64
	boxes              []displayedCanvasBox
	curves             []canvasDrawnCurve
	marquee, moveReady bool
	groupGrab          ui.Rect
	linkTool           canvasConnectTool
}

func projectCanvasFrame(data *WorkspaceData, model canvasFrameState, width float32) canvasFrame {
	fallbackWidth := 0.0
	if validViewport(model.viewport) {
		fallbackWidth = float64(width) / model.viewport.Zoom
	}
	layoutWidth := workspaceCanvasLayoutWidth(data, fallbackWidth)
	viewport := model.gesture.displayedViewport(model.viewport)
	boxes := displayCanvasWorld(data.canvasWorldBoxes(data.Mode, layoutWidth, workspaceCanvasGroupSpacing(data)), viewport)
	gesture := model.gesture
	if model.pendingMove != nil {
		model.pendingMove.previewCanvasMove(boxes, viewport.Zoom)
	}
	gesture.previewCanvasMove(boxes, viewport.Zoom)
	gesture.previewCanvasResize(boxes)
	marquee := gesture.scope.workspace != nil && !gesture.pan && gesture.marqueeStarted()
	primary, selected, edges := model.primary, model.selected, model.selectedEdges
	if marquee {
		primary, selected, edges = 0, gesture.marqueeSelection(boxes), nil
	} else if model.assetsOwnSelection {
		primary, selected, edges = 0, nil, nil
	}
	for i := range boxes {
		id := boxes[i].item.ID
		boxes[i].selected = id == primary || slices.Contains(selected, id)
	}
	var edgesForGeometry []service.RelationshipInfo
	if model.canvas != nil {
		edgesForGeometry = model.canvas.Relationships
	}
	curves := canvasDrawnCurves(ui.Rect{}, boxes, edgesForGeometry, viewport)
	var groupGrab ui.Rect
	if model.groupGrab {
		groupGrab = canvasMarqueeBounds(boxes, model.primary, model.selected)
	}
	return canvasFrame{source: model.canvas, viewport: viewport, gesture: gesture, primary: model.primary,
		selectedEdges: edges, boxes: boxes, curves: curves, marquee: marquee,
		moveReady: model.moveReady, groupGrab: groupGrab, linkTool: model.dock.tool}
}

func canvasWorkspace(data *WorkspaceData, selectedID int64, actions workspaceActions) func() {
	c := ui.Current()
	frame := ui.NewMemoFunc(func() canvasFrame {
		model := canvasFrameState{dock: canvasDockState{tool: actions.CanvasConnect}, canvas: data.Canvas, viewport: data.Viewport, gesture: actions.CanvasGesture,
			primary: selectedID, selected: actions.SelectedCanvasIDs, selectedEdges: actions.SelectedCanvasEdges,
			assetsOwnSelection: actions.Drawers.assetsOwnSelection}
		if actions.CanvasFrame != nil {
			model = actions.CanvasFrame()
		}
		return projectCanvasFrame(data, model, c.Size().Get().Width)
	}, func(_, _ canvasFrame) bool { return false })
	mode := data.Mode
	ui.Column().Key("canvas-workspace").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		ui.Row().Key("canvas-surface").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			host := ui.Box().Key(struct {
				generation uint64
				mode       string
			}{actions.WorkspaceGeneration, mode}).
				Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill), s.Background(func() s.Color { return canvasShellBackground(c.Theme()) })).
				Role(ui.RoleRegion).Label("Canvas viewport")
			if actions.CanvasHost != nil {
				host.Ref(actions.CanvasHost)
			}
			if actions.OnCanvasHostLayout != nil {
				ui.Watch(host.Size().Get, func(_, _ ui.Size) {
					c.Post(actions.OnCanvasHostLayout)
				})
			}
			// Pointer input uses the last painted geometry, including between
			// a wheel event and the next repaint.
			var painted canvasFrame
			if actions.CanvasPointer != nil {
				host.Focusable().Style(s.Overflow(s.Clip))
				bindCanvasCursor(host, actions.CanvasPageFocus, frame)
				bindSurfaceInput(host, host, func(event surfaceInput) bool {
					return actions.CanvasPointer(event, painted)
				})
			}
			drawerPlacement := func() *canvasAssetsShelfView {
				if actions.CanvasDrawerActions != nil {
					return actions.CanvasDrawerActions().placement
				}
				if actions.FocusCanvas {
					return nil
				}
				return actions.Drawers.placement
			}
			if actions.CanvasDrawerActions != nil || actions.Drawers.placement != nil {
				host.ObserveInput(func(event ui.InputEvent) {
					if drawer := drawerPlacement(); drawer != nil {
						drawer.observe(event, frame.Peek().viewport)
					}
				})
				host.OnDrop(func(source canvasShelfAssetSource, _ ui.Point) {
					if drawer := drawerPlacement(); drawer != nil {
						drawer.drop(source)
					}
				})
			}
			if actions.CanvasNudge != nil {
				canvasNudgeKeys(host, func(delta chronolayout.Point) bool { return actions.CanvasNudge(delta, true) })
			}
			if actions.CanvasDrop != nil {
				host.OnFileDrop(actions.CanvasDrop)
			}

			var promotions []canvasPosterProjection
			ui.Effect(func() {
				frame.Get()
				if actions.CanvasPosterRevision != nil {
					actions.CanvasPosterRevision()
				}
				host.Repaint()
			})
			host.Draw(func(p *ui.Painter, bounds ui.Rect) {
				f := frame.Peek()
				painted = f
				drawCanvasPaper(p, bounds, f.viewport, p.Theme().Dark)
				if actions.SetCanvasPosters != nil {
					keys := visibleCanvasPosterKeys(f.boxes, bounds.W, bounds.H, f.primary, data.restoredCanvasPoseForMode(mode).edit)
					promotions = nil
					if !f.gesture.pan && f.gesture.move == nil && f.gesture.resize == nil && !f.marquee {
						promotions = projectedCanvasPosters(f.boxes, keys, f.primary, f.viewport, bounds, p.Scale(), mode)
					}
					actions.SetCanvasPosters(p, f.source, keys, promotions)
				}
				drawCanvasEdges(p, bounds, f.curves, f.selectedEdges, float32(f.viewport.Zoom))
				if actions.CanvasCurveObserver != nil {
					if observe := actions.CanvasCurveObserver(); observe != nil {
						recorded := make([]canvasDrawnCurve, len(f.curves))
						for i, curve := range f.curves {
							recorded[i] = offsetCanvasCurve(curve, bounds)
						}
						observe(recorded)
					}
				}
			}).DrawOver(func(p *ui.Painter, bounds ui.Rect) {
				drawCanvasLinkPreview(p, bounds, frame.Peek().gesture, p.Theme())
			}).Children(func() {
				if actions.RenderCanvasMenu != nil {
					actions.RenderCanvasMenu()
				}
				ui.Show(func() bool { return len(frame.Get().boxes) == 0 }, func() { canvasEmptyCard(len(data.Assets) != 0) })
				visible := func() []displayedCanvasBox {
					f, size := frame.Get(), c.Size().Get()
					var boxes []displayedCanvasBox
					for _, box := range f.boxes {
						rect := box.bounds
						if rect.X <= size.Width && rect.Y <= size.Height && rect.X+rect.W >= 0 && rect.Y+rect.H >= 0 ||
							f.gesture.scope.workspace != nil && f.gesture.node == box.item.ID {
							boxes = append(boxes, box)
						}
					}
					return boxes
				}
				ui.ForStore(visible, func(box displayedCanvasBox) int64 { return box.item.ID }, func(row *ui.Store[displayedCanvasBox]) {
					renderRetainedCanvasCard(host, row, frame, func() canvasFrame { return painted }, actions, func() []canvasPosterProjection { return promotions })
				})
				ui.DynamicOn(func() ui.Rect {
					f := frame.Get()
					if !f.marquee {
						return ui.Rect{}
					}
					return f.gesture.rect()
				}, func(box ui.Rect) {
					if box.W > 0 && box.H > 0 {
						ui.Box().Style(s.Position(s.Absolute), s.Left(box.X), s.Top(box.Y), s.Width(box.W), s.Height(box.H),
							s.ZIndex(canvasSelectedCardZ+1), s.BorderWidth(1), s.BorderColor(s.Palette.Accent))
					}
				})
				if actions.RenderCanvasEdgeKeys != nil {
					actions.RenderCanvasEdgeKeys(host, frame.Get)
				}
			})
		})
	})
	return func() {
		renderCanvasDrawers(data, actions, frame.Peek().selectedEdges)
	}
}

func renderCanvasDrawers(data *WorkspaceData, actions workspaceActions, selectedEdges []int64) {
	if actions.FocusCanvas {
		return
	}
	drawAssets := func() {
		if !actions.Drawers.assetsVisible || actions.Drawers.renderAssets == nil {
			return
		}
		c := ui.Current()
		if extendedWorkspace {
			actions.Drawers.renderAssets(data, actions, c.Theme())
			return
		}
		// Floating Assets bind paint colors in place. Its gallery geometry
		// needs only the stable spacing of the theme at construction.
		actions.Drawers.renderAssets(data, actions, ui.Untrack(c.Theme))
	}
	if actions.Drawers.renderFloating != nil {
		actions.Drawers.renderFloating(drawAssets)
		return
	}
	if actions.Drawers.assetsVisible && actions.Drawers.renderAssets != nil {
		renderCanvasDrawerOverlay(false, actions.Drawers.assetsWidth, drawAssets)
	}
	if actions.Drawers.renderInspector != nil {
		renderCanvasDrawerOverlay(true, actions.Drawers.inspectorWidth, func() {
			actions.Drawers.renderInspector(selectedEdges)
		})
	}
}

func renderRetainedCanvasCard(host ui.Element, row *ui.Store[displayedCanvasBox], frame *ui.Memo[canvasFrame], painted func() canvasFrame,
	actions workspaceActions, promotions func() []canvasPosterProjection) {
	id := row.Peek().item.ID
	zoom := func() float32 { return float32(frame.Get().viewport.Zoom) }
	// MyGo exposes button children as presentational. Keep the two
	// independent buttons under one hover and focus boundary instead.
	card := ui.Box().Key(id).Style(s.Position(s.Absolute),
		s.Left(func() float32 { return row.Get().bounds.X }), s.Top(func() float32 { return row.Get().bounds.Y }),
		s.Width(func() float32 { return row.Get().bounds.W }), s.Height(func() float32 { return row.Get().bounds.H }),
		s.ZIndex(func() int {
			if row.Get().selected {
				return canvasSelectedCardZ
			}
			return 0
		}))
	var node ui.Element
	card.Children(func() {
		node = ui.ButtonBase().Key(id).Disabled(!actions.CanvasInteractive).
			Label(func() string { return fmt.Sprintf("%s · %d", row.Get().item.FileName, id) }).
			Checked(func() bool { return row.Get().selected }).
			Description(func() string {
				if row.Get().item.Missing {
					return "File not found on disk"
				}
				return ""
			}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			box, z := row.Get(), zoom()
			corner := min(8*z, box.bounds.W/2, box.bounds.H/2)
			if box.item.Missing {
				return s.Of(s.Radius(corner), s.BorderColor(s.Transparent), s.Padding(12*z))
			}
			return s.Of(s.Radius(corner, corner, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(12*z))
		}))
		node.Children(func() {
			type posterView struct {
				bitmap  *ui.Bitmap
				missing bool
			}
			ui.DynamicOn(func() posterView {
				box := row.Get()
				if box.item.Missing || actions.CanvasPoster == nil {
					return posterView{missing: box.item.Missing}
				}
				return posterView{bitmap: actions.CanvasPoster(posterKey(box.item))}
			}, func(poster posterView) {
				if poster.bitmap == nil {
					placeholder := drawCanvasCardFallback(zoom, poster.missing)
					ui.Effect(func() { zoom(); placeholder.Repaint() })
					return
				}
				var promoted func(*ui.Painter) *ui.Bitmap
				if actions.CanvasPromotedPoster != nil {
					promoted = func(p *ui.Painter) *ui.Bitmap {
						key := posterKey(row.Peek().item)
						for _, projection := range promotions() {
							if projection.key == key {
								return actions.CanvasPromotedPoster(p, frame.Peek().source, projection)
							}
						}
						return nil
					}
				}
				surface := canvasPosterCard(func() ui.Rect { return row.Get().bounds }, poster.bitmap, promoted)
				if actions.CanvasPosterRevision != nil {
					ui.Effect(func() { actions.CanvasPosterRevision(); surface.Repaint() })
				}
			})
		})
		if actions.OpenLightbox != nil && actions.CanvasInteractive {
			renderCanvasPreviewButton(card, node, row, frame, actions)
		}
	})
	if actions.CanvasInteractive {
		node.Style(s.Dynamic(func() s.Attr {
			return s.Cursor(canvasCardCursor(frame.Get(), row.Get()))
		}))
	}
	if actions.CanvasCardFocus != nil {
		focus := actions.CanvasCardFocus
		node.OnFocus(func(focused bool) {
			if focused {
				*focus = node
			} else if *focus == node {
				*focus = ui.Element{}
			}
		})
		ui.OnCleanup(func() {
			if *focus == node {
				*focus = ui.Element{}
				host.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
	}
	selectItem := func() {
		if actions.CanvasInteractive && actions.SelectAsset != nil {
			actions.SelectAsset(id)
		}
	}
	bindSurfaceInput(host, node, func(event surfaceInput) bool {
		f := painted()
		if actions.CanvasPointer != nil && actions.CanvasPointer(event, f) {
			return true
		}
		if !actions.CanvasInteractive || event.Kind != ui.InputPointerUp || event.Canceled || event.Button != 0 ||
			canvasAssetAt(f.boxes, ui.Point{X: event.X, Y: event.Y}) != id {
			return false
		}
		tool := actions.CanvasConnect
		if actions.CanvasFrame != nil {
			tool = actions.CanvasFrame().dock.tool
		}
		if event.Clicks == 2 && actions.OpenLightbox != nil && (tool == noCanvasConnect || tool == connectCanvasReverse) {
			actions.OpenLightbox(id)
		} else {
			selectItem()
		}
		return true
	})
	node.OnShortcut(0, ui.KeyEnter, selectItem).OnShortcut(0, ui.KeySpace, selectItem)
	if actions.CanvasNudge != nil {
		canvasNudgeKeys(node, func(delta chronolayout.Point) bool { return actions.CanvasNudge(delta, false) },
			func() bool { return row.Peek().selected })
	}
	ui.Dynamic(func() {
		box, f := row.Get(), frame.Get()
		if !box.selected {
			return
		}
		z := float32(f.viewport.Zoom)
		canvasSelectionRing(id, box.bounds, z)
		if !f.marquee && actions.CanvasResize && f.gesture.move == nil && !f.gesture.pan {
			drawCanvasResizeControls(box.bounds, z)
		}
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

func canvasSelectionRing(id int64, bounds ui.Rect, zoom float32) {
	offset := 4 * zoom
	ui.Box().Key(struct{ selectedID int64 }{id}).Style(s.Position(s.Absolute), s.ZIndex(canvasSelectedCardZ), s.Left(bounds.X-offset), s.Top(bounds.Y-offset), s.Width(bounds.W+2*offset), s.Height(bounds.H+2*offset)).IgnoreInput(true).
		Draw(func(p *ui.Painter, ring ui.Rect) {
			radius := min(12*zoom, ring.W/2, ring.H/2)
			p.Border(ring, s.RGB(0, 103, 198), 2*zoom, radius)
			inner := ui.Rect{X: ring.X + 2*zoom, Y: ring.Y + 2*zoom, W: ring.W - 4*zoom, H: ring.H - 4*zoom}
			p.Border(inner, canvasShellBackground(p.Theme()), 2*zoom, max(0, radius-2*zoom))
		})
}

func drawCanvasCardFallback(scale func() float32, missing bool) ui.Element {
	placeholder := ui.Box().Key("canvas-placeholder").Style(s.Position(s.Absolute), s.Width(s.Fill), s.Height(s.Fill)).IgnoreInput(true).Draw(func(p *ui.Painter, bounds ui.Rect) {
		zoom := ui.Untrack(scale)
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
			p.StrokeDashed(bounds, s.Palette.Danger, min(8*zoom, bounds.W/2, bounds.H/2), max(1, 1.5*zoom))
		}
	})
	if missing {
		size := func() float32 { return max(1, 18*scale()) }
		ui.Box().Key("canvas-file-missing").Style(s.Position(s.Absolute), s.Top(func() float32 { return 6 * scale() }), s.Right(func() float32 { return 6 * scale() }), s.Width(size), s.Height(size), s.Radius(func() float32 { return size() / 2 }), s.Background(s.RGB(91, 91, 91)), s.Align(s.Center), s.Justify(s.Center)).IgnoreInput(true).
			Role(ui.RoleImage).Label("File not found on disk").Children(func() {
			ui.Text("!").Style(s.FontSize(func() float32 { return max(1, 11*scale()) }), s.FontWeight(700), s.TextColor(s.RGB(255, 255, 255)))
		})
	}
	return placeholder
}
