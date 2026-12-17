package nativeui

import (
	"math"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const canvasLinkDragThreshold = 5

func (g canvasPointerGesture) linkStarted() bool {
	return g.link && math.Hypot(float64(g.end.X-g.start.X), float64(g.end.Y-g.start.Y)) >= canvasLinkDragThreshold
}

func (d *Desktop) canvasLinkTargetOnUI(scope canvasPointerScope, boxes []displayedCanvasBox, zoom float64, point ui.Point, host ui.Rect) int64 {
	// Captured moves may leave the viewport. A clipped card must not
	// become a target merely because its projected bounds extend outside.
	if host.W > 0 && host.H > 0 && !pointInsideCanvasRect(ui.Rect{W: host.W, H: host.H}, point) {
		return 0
	}
	target, _, _ := d.canvasPointerHitOnUI(scope, boxes, zoom, point)
	return target
}

func (d *Desktop) finishCanvasLinkOnUI(g canvasPointerGesture, target int64) {
	if g.scope != d.canvasPointerScopeOnUI() || !d.canEditCanvasRelationshipsOnUI(g.scope) {
		return
	}
	d.selectCanvasAssetOnUI(g.node)
	if target == 0 {
		return // released over the background
	}
	d.queueCanvasLinkOnUI(g.scope, g.node, target)
}

func (d *Desktop) queueCanvasLinkOnUI(scope canvasPointerScope, source, target int64) {
	if reason := canvasLinkRejection(scope.canvas, source, target); reason != "" {
		if pendingCanvasLink(d.currentCanvasConnectOnUI().tool) {
			d.showScopedWorkspaceActionFailureOnUI(pendingLinkFailureTitle, reason, pendingLinkFailureScope)
		} else {
			d.showCanvasOperationFailureOnUI("Link relationship", reason)
		}
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.clearWorkspaceActionFailureOnUI(pendingLinkFailureTitle, pendingLinkFailureScope)
	d.queueCanvasEditOnUI(canvasEditRequest{
		relationship: linkCanvasRelationship, linkSource: source, linkTarget: target, revision: scope.canvas.Layout.Revision,
	})
}

// Match Wails' preview validation against rendered data. The service repeats
// validation, including real file availability, in the guarded transaction.
func canvasLinkRejection(canvas *service.CanvasData, source, target int64) string {
	if target == 0 {
		return ""
	}
	var sourceAvailable, targetAvailable bool
	for _, image := range canvas.Images {
		if !image.Missing && !image.Trashed {
			sourceAvailable = sourceAvailable || image.ID == source
			targetAvailable = targetAvailable || image.ID == target
		}
	}
	if !sourceAvailable || !targetAvailable {
		return "An image is unavailable."
	}
	if target == source {
		return "An image cannot be related to itself."
	}
	outgoing := make(map[int64][]int64, len(canvas.Relationships))
	for _, edge := range canvas.Relationships {
		if edge.SourceImageID == source && edge.DerivedImageID == target {
			return "This relationship already exists."
		}
		outgoing[edge.SourceImageID] = append(outgoing[edge.SourceImageID], edge.DerivedImageID)
	}
	stack, seen := []int64{target}, map[int64]bool{}
	for len(stack) != 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == source {
			return "This relationship creates a cycle."
		}
		if !seen[n] {
			seen[n] = true
			stack = append(stack, outgoing[n]...)
		}
	}
	return ""
}

func drawCanvasLinkPreview(p *ui.Painter, bounds ui.Rect, g canvasPointerGesture, theme *ui.Theme) {
	if !g.linkStarted() {
		return
	}
	var path ui.Path
	path.MoveTo(bounds.X+g.start.X, bounds.Y+g.start.Y).
		LineTo(bounds.X+g.end.X, bounds.Y+g.end.Y).Cap(ui.RoundCap)
	color := theme.Accent
	switch {
	case g.linkTarget == 0:
		path.Dash(0, 6, 5)
	case g.linkError != "":
		color = theme.Danger
	default:
		color = theme.Success
	}
	p.Clip(bounds, 0, func() { p.StrokePath(&path, 2, color) })
}
