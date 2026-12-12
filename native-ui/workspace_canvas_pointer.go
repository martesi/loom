package nativeui

import (
	"iter"
	"math"
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasPointerScope struct {
	workspace  *WorkspaceData
	canvas     *service.CanvasData
	mode       string
	viewport   service.Viewport
	generation uint64
}

type canvasPointerGesture struct {
	scope      canvasPointerScope
	start, end ui.Point
	button     int
	node       int64
	shift      bool
	group      bool
	pan        bool
	dragged    bool
	mayMove    bool
	fromAssets bool
	move       *canvasMove
	resize     *canvasResize
	anchor     []int64
	link       bool
	linkTarget int64
	linkError  string
}

func (d *Desktop) canvasPointerScopeOnUI() canvasPointerScope {
	if d.palette.Open || d.trashConfirmation != nil || d.folderCreate != nil {
		return canvasPointerScope{}
	}
	return d.canvasWorkspaceScopeOnUI()
}

func (d *Desktop) canvasWorkspaceScopeOnUI() canvasPointerScope {
	if d.closed || d.loading || d.page != canvasPage || d.workspace == nil ||
		d.modeReconciliationRequired || d.modeCommandID != 0 || d.settingsOpen ||
		d.lightbox != nil || d.inspectorModalOnUI() || d.promptLibrary.open {
		return canvasPointerScope{}
	}
	w := d.workspace
	return canvasPointerScope{w, w.Canvas, w.Mode, w.Viewport, d.generation}
}

func (d *Desktop) canvasPointerInputOnUI() (
	handle func(surfaceInput, []displayedCanvasBox) bool, observe func(ui.InputEvent),
) {
	c := ui.Current()
	scope := d.canvasPointerScopeOnUI()
	if d.canvasPointer.scope != scope {
		d.canvasPointer = canvasPointerGesture{}
	}
	if scope.workspace == nil {
		return nil, nil
	}
	// Wails reserves Space for canvas navigation only off interactive
	// controls. Keep native buttons' Space activation when they have focus.
	spaceDown := c.KeyDown(ui.KeySpace) && (d.canvasHost.Focused() || d.pageFocus.Focused())
	// Hit testing stays aligned to the displayed boxes until repaint.
	frameViewport := d.canvasPointer.displayedViewport(scope.viewport)
	frameBounds := d.canvasHost.Bounds()
	frameAssetsOwnSelection := d.canvasSelectionUsesAssetsOnUI()
	// A sibling can replace MyGo's capture without ending our press.
	// Observe second presses before routing, even if they miss the Canvas.
	interrupted := false
	observe = func(event ui.InputEvent) {
		if event.Kind != ui.InputPointerDown {
			return
		}
		d.runOnUI(func() {
			interrupted = d.canvasPointer.scope == scope && scope == d.canvasPointerScopeOnUI()
			if interrupted {
				d.canvasPointer = canvasPointerGesture{}
			}
		})
	}
	handle = func(event surfaceInput, boxes []displayedCanvasBox) bool {
		handled := false
		d.runOnUI(func() {
			if scope != d.canvasPointerScopeOnUI() {
				if d.canvasPointer.scope == scope {
					d.canvasPointer = canvasPointerGesture{}
				}
				return
			}
			if event.Kind == ui.InputPointerDown && interrupted {
				// This second press must not start a new gesture either.
				interrupted, handled = false, true
				return
			}
			if d.canvasContextMenu != nil {
				handled = true
				return
			}
			handled = d.handleCanvasPointerOnUI(scope, event, boxes, frameViewport, frameBounds, spaceDown, frameAssetsOwnSelection)
			// A frame can receive several wheel/pinch events. Advance this
			// callback's viewport after its own accepted event, but still
			// reject external viewport, repository or mode changes.
			// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
			if handled && (event.Kind == inputScroll || event.Kind == inputZoom) && d.workspace == scope.workspace {
				scope.viewport = d.workspace.Viewport
			}

		})
		return handled
	}
	return handle, observe
}

func (d *Desktop) handleCanvasPointerOnUI(scope canvasPointerScope, event surfaceInput, boxes []displayedCanvasBox, frameViewport service.Viewport, frameBounds ui.Rect, spaceDown, frameAssetsOwnSelection bool) bool {
	point := ui.Point{X: event.X, Y: event.Y}
	g := d.canvasPointer
	active := g.scope.workspace != nil
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	switch event.Kind {
	case ui.InputKeyDown:
		// Only the focused Canvas host receives these keys. Keep text,
		// toolbars, and the separate Assets Trash shortcut out of this path.
		if active || d.trashConfirmation != nil || event.Mods != 0 || event.Repeat {
			return false
		}
		switch event.Key {
		case ui.KeyDelete, ui.KeyBackspace:
			return d.unlinkSelectedCanvasEdgesOnUI()
		}
		return false
	case ui.InputPointerDown:
		if event.Button == 0 {
			d.canvasDrawers.assetsActive = false
		}
		if active {
			// A second press can replace capture. Cancel rather than leave the
			// first gesture waiting for a release the host no longer receives.
			d.canvasPointer = canvasPointerGesture{}
			return true
		}
		shift := event.Mods&ui.Shift != 0
		var node int64
		var resizeBox displayedCanvasBox
		var control *canvasResizeControl
		if frameAssetsOwnSelection {
			// Pressing the Canvas changes ownership before the next paint.
			// Only test card bounds when the current frame hid the grips.
			node = canvasAssetAt(boxes, point)
		} else {
			node, resizeBox, control = d.canvasPointerHitOnUI(scope, boxes, frameViewport.Zoom, point)
		}
		// React Flow allows middle drag over a node before checking pane modifiers.
		pan := event.Button == 2 && node != 0 ||
			!shift && event.Mods&ui.Ctrl == 0 && (event.Button == 1 || event.Button == 2 || spaceDown && event.Button == 0)
		// Wails reserves Shift for marquee and Ctrl/Meta drags for relationship editing.
		// A wheel event can advance the camera before this frame repaints.
		// Selection may use the painted frame; edits need visible, current geometry.
		tool := d.currentCanvasConnectOnUI().tool
		if !pan && event.Button == 0 && event.Mods == 0 && node != 0 &&
			(tool == connectCanvasDerivative || tool == connectCanvasSource) {
			// Let the card's activation own this choice instead of capturing
			// it as a geometry drag. Keyboard activation uses the same path.
			return false
		}
		geometry := !pan && event.Button == 0 && event.Mods&(ui.Shift|ui.Ctrl|ui.Super) == 0 &&
			frameViewport == scope.viewport && d.canvasGeometryReadyOnUI(scope)
		if geometry && control != nil {
			if resize := beginCanvasResize(scope, resizeBox, *control); resize != nil {
				d.canvasPointer = canvasPointerGesture{
					scope: scope, start: point, end: point, button: event.Button, node: resize.expected.ImageID, resize: resize,
				}
				return true
			}
		}
		// A marquee leaves a selection rectangle that can grab the whole
		// group, even when the pointer is not over one of its cards.
		group := !frameAssetsOwnSelection && !pan && event.Button == 0 && node == 0 && event.Mods&(ui.Shift|ui.Ctrl|ui.Super) == 0 &&
			d.canvasMarqueeContainsOnUI(scope, boxes, point)
		mayMove := geometry && (node != 0 || group)
		link := !pan && !shift && event.Button == 0 && node != 0 &&
			event.Mods&(ui.Ctrl|ui.Super) != 0 && frameViewport == scope.viewport &&
			d.canEditCanvasRelationshipsOnUI(scope)
		// Secondary menus share the accepted right-pan grab. Blocked
		// modifiers must not take capture, even for a stationary press.
		if !pan && (event.Button != 0 || !mayMove && node != 0 && event.Mods&(ui.Shift|ui.Ctrl|ui.Super) == 0) {
			return false
		}
		d.canvasPointer = canvasPointerGesture{
			scope: scope, start: point, end: point, button: event.Button, node: node, shift: shift,
			group: group, pan: pan, mayMove: mayMove, link: link, fromAssets: frameAssetsOwnSelection,
		}
		if !frameAssetsOwnSelection && !pan && event.Mods&(ui.Shift|ui.Ctrl|ui.Super) != 0 {
			d.canvasPointer.anchor = append([]int64{d.selectedID}, d.selectedCanvasIDs...)
		}
		return true
	case inputPointerMove:
		if !active {
			return false
		}
		g.end = point
		if g.button == 1 {
			g.dragged = g.dragged || g.moved()
		}
		if g.linkStarted() {
			target := d.canvasLinkTargetOnUI(scope, boxes, frameViewport.Zoom, point, frameBounds)
			if target != g.linkTarget {
				g.linkTarget = target
				g.linkError = canvasLinkRejection(scope.canvas, g.node, target)
			}
		} else if g.linkTarget != 0 {
			g.linkTarget, g.linkError = 0, ""
		}
		if g.mayMove && g.move == nil && g.moved() {
			// The first move beyond React Flow's 1-pixel threshold fixes
			// the grab offset; only later moves translate the rectangles.
			g.move = d.beginCanvasMoveOnUI(g, boxes)
		}
		d.canvasPointer = g
		return true
	case ui.InputPointerUp:
		if !active || event.Button != g.button {
			return false
		}
		d.canvasPointer = canvasPointerGesture{}
		if event.Canceled {
			return true
		}
		if g.resize != nil {
			if request, changed := g.resizeRequest(); changed {
				d.queueCanvasEditOnUI(request)
			}
			return true
		}
		if g.move != nil {
			if request, changed := g.moveRequest(); changed {
				d.queueCanvasEditOnUI(request)
			}
			return true
		}
		g.end = point
		if g.button == 1 && !g.dragged && !g.moved() {
			if pointInsideCanvasRect(ui.Rect{W: frameBounds.W, H: frameBounds.H}, point) {
				if target, ok := d.canvasContextTargetOnUI(scope, boxes, frameViewport, point); ok {
					d.openCanvasContextMenuOnUI(scope, target, point)
				}
			}
			return true
		}
		if g.linkStarted() {
			target := d.canvasLinkTargetOnUI(scope, boxes, frameViewport.Zoom, point, frameBounds)
			d.finishCanvasLinkOnUI(g, target)
			return true
		}
		if g.pan {
			if next := g.previewViewport(); next != scope.viewport && validViewport(next) {
				d.changeCameraOnUI(next)
			}
		} else if g.marqueeStarted() {
			d.setCanvasSelectionOnUI(g.marqueeSelection(boxes))
			if len(d.selectedCanvasIDs) > 0 {
				d.canvasMarquee = &canvasMarqueeSelection{
					workspace: scope.workspace, mode: scope.mode, generation: scope.generation,
					primary: d.selectedID, additional: slices.Clone(d.selectedCanvasIDs),
				}
			}
		} else if g.node != 0 {
			node, _, _ := d.canvasPointerHitOnUI(scope, boxes, frameViewport.Zoom, point)
			if (!g.moved() || g.link) && node == g.node {
				if event.Clicks == 2 && d.openLightboxOnUI(g.node) {
					return true
				}
				if g.fromAssets {
					// The first Canvas action starts a new visible selection.
					d.selectCanvasAssetOnUI(g.node)
				} else {
					d.selectModifiedCanvasAssetOnUI(g.node, event.Mods)
				}
			}
		} else if !g.group {
			if !g.moved() && scope.canvas != nil {
				curves := canvasDrawnCurves(ui.Rect{}, boxes, scope.canvas.Relationships, frameViewport)
				if id := nearestCanvasEdge(curves, point, frameViewport.Zoom); id != 0 {
					if event.Mods == 0 && d.completeCanvasConnectOnUI(scope, id, true) {
						return true
					}
					d.selectCanvasEdgeOnUI(id, !g.fromAssets && event.Mods&ui.Shift != 0)
					d.canvasEdgeFocus.request(scope, id)
					return true
				}
			}
			d.selectCanvasAssetOnUI(0)
			if d.canvasDrawers.inspectorOpen && !d.canvasDrawers.inspectorPinned {
				// TODO(mygo 1.0): setCanvasDrawerOpenOnUI reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
				d.setCanvasDrawerOpenOnUI(true, false)
			}
		}
		return true
	case inputScroll, inputZoom:
		if active {
			return true
		}
		next := scope.viewport
		if event.Kind == inputZoom {
			next = zoomCanvasAt(next, float64(event.Scale), point)
		} else if spaceDown || event.Mods&(ui.Cmd|ui.Ctrl) != 0 {
			// Wails' pinned React Flow uses 2^wheelDelta with 0.002 for
			// pixel input. MyGo already reports DIPs, not DOM deltaMode.
			exponent := -float64(event.DY) * 0.002
			if runtime.GOOS == "darwin" && event.Mods&ui.Ctrl != 0 {
				exponent *= 10
			}
			next = zoomCanvasAt(next, math.Exp2(exponent), point)
		} else {
			dx, dy := float64(event.DX), float64(event.DY)
			if runtime.GOOS != "darwin" && event.Mods&ui.Shift != 0 {
				dx, dy = dy, 0
			}
			// React Flow's panOnScrollSpeed default is 0.5. Its graph-space
			// division by zoom cancels D3's translation back into pixels.
			next.X -= dx * 0.5
			next.Y -= dy * 0.5
		}
		if next != scope.viewport && validViewport(next) {
			d.changeCameraOnUI(next)
		}
		return true
	default:
		return false
	}
}

func (g canvasPointerGesture) displayedViewport(viewport service.Viewport) service.Viewport {
	if g.pan {
		return g.previewViewport()
	}
	return viewport
}

func (g canvasPointerGesture) previewViewport() service.Viewport {
	viewport := g.scope.viewport
	viewport.X += float64(g.end.X - g.start.X)
	viewport.Y += float64(g.end.Y - g.start.Y)
	return viewport
}

func (g canvasPointerGesture) marqueeStarted() bool {
	return !g.group && (g.node == 0 || g.shift) && g.moved()
}

func (g canvasPointerGesture) moved() bool {
	return math.Hypot(float64(g.end.X-g.start.X), float64(g.end.Y-g.start.Y)) > 1
}

func (g canvasPointerGesture) rect() ui.Rect {
	x, y := min(g.start.X, g.end.X), min(g.start.Y, g.end.Y)
	return ui.Rect{X: x, Y: y, W: max(g.start.X, g.end.X) - x, H: max(g.start.Y, g.end.Y) - y}
}

func (g canvasPointerGesture) marqueeSelection(boxes []displayedCanvasBox) []int64 {
	return append(slices.Clone(g.anchor), canvasMarqueeAssets(boxes, g.rect())...)
}

// Match the painted ZIndex order without changing Tab, marquee or model order.
func canvasCardHitOrder(boxes []displayedCanvasBox) iter.Seq[displayedCanvasBox] {
	return func(yield func(displayedCanvasBox) bool) {
		for _, selected := range [...]bool{true, false} {
			for _, box := range slices.Backward(boxes) {
				if box.selected == selected && !yield(box) {
					return
				}
			}
		}
	}
}

func canvasAssetAt(boxes []displayedCanvasBox, point ui.Point) int64 {
	for box := range canvasCardHitOrder(boxes) {
		if pointInsideCanvasRect(box.bounds, point) {
			return box.item.ID
		}
	}
	return 0
}

func pointInsideCanvasRect(rect ui.Rect, point ui.Point) bool {
	return rect.X <= point.X && point.X < rect.X+rect.W && rect.Y <= point.Y && point.Y < rect.Y+rect.H
}

func canvasMarqueeAssets(boxes []displayedCanvasBox, rect ui.Rect) []int64 {
	if rect.W <= 0 || rect.H <= 0 {
		return nil
	}
	var ids []int64
	for _, box := range boxes {
		b := box.bounds
		if b.X < rect.X+rect.W && b.X+b.W > rect.X && b.Y < rect.Y+rect.H && b.Y+b.H > rect.Y {
			ids = append(ids, box.item.ID)
		}
	}
	return ids
}

func (d *Desktop) selectModifiedCanvasAssetOnUI(id int64, mods ui.Modifiers) {
	selected := d.selectedID == id || slices.Contains(d.selectedCanvasIDs, id)
	if mods&ui.Shift != 0 {
		ids := append([]int64{d.selectedID}, d.selectedCanvasIDs...)
		if selected {
			ids = slices.DeleteFunc(ids, func(current int64) bool { return current == id })
		} else {
			ids = append(ids, id)
		}
		d.setCanvasSelectionOnUI(ids)
	} else if mods&(ui.Ctrl|ui.Super) == 0 || !selected {
		// React Flow uses Shift alone to extend; Ctrl/Meta preserves a
		// selected card but does not add an unselected card to the group.
		d.selectCanvasAssetOnUI(id)
	}
}

func (d *Desktop) setCanvasSelectionOnUI(ids []int64) {
	selection := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			selection = append(selection, id)
		}
	}
	if len(selection) == 0 {
		d.selectCanvasAssetOnUI(0)
		return
	}
	// The first selected asset remains the details/relationship owner.
	d.selectCanvasAssetOnUI(selection[0])
	d.selectedCanvasIDs = selection[1:]
}

func (d *Desktop) pruneCanvasSelectionOnUI() {
	if d.workspace == nil {
		d.selectedCanvasIDs = nil
		return
	}
	d.selectedCanvasIDs = slices.DeleteFunc(slices.Clone(d.selectedCanvasIDs), func(id int64) bool {
		return !modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, id)
	})
}

func zoomCanvasAt(viewport service.Viewport, factor float64, point ui.Point) service.Viewport {
	if !validViewport(viewport) || factor <= 0 || !finiteCanvasValue(factor) {
		return viewport
	}
	next := zoomViewport(viewport, factor)
	x, y := float64(point.X), float64(point.Y)
	scale := next.Zoom / viewport.Zoom
	next.X = x - (x-viewport.X)*scale
	next.Y = y - (y-viewport.Y)*scale
	return next
}
