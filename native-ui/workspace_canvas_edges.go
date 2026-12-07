package nativeui

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const canvasEdgeStrokeWidth = 1.5

type canvasDrawnPoint struct {
	X float32
	Y float32
}

// canvasDrawnCurve records the exact four points passed to MoveTo and CubeTo.
type canvasDrawnCurve struct {
	EdgeID string
	Source string
	Target string
	Points [4]canvasDrawnPoint
}

func drawCanvasEdges(
	painter *ui.Painter,
	host ui.Rect,
	boxes []displayedCanvasBox,
	relationships []service.RelationshipInfo,
	viewport service.Viewport,
	color ui.Color,
) []canvasDrawnCurve {
	byID := make(map[int64]displayedCanvasBox, len(boxes))
	for _, box := range boxes {
		byID[box.item.ID] = box
	}
	curves := make([]canvasDrawnCurve, 0, len(relationships))
	for _, relationship := range relationships {
		from, hasFrom := byID[relationship.SourceImageID]
		to, hasTo := byID[relationship.DerivedImageID]
		if !hasFrom || !hasTo {
			continue
		}
		curve := canvasDrawnCurveFor(
			strconv.FormatInt(relationship.ID, 10), from, to, viewport, host,
		)
		if canvasDrawnCurveFinite(curve) {
			curves = append(curves, curve)
		}
	}
	painter.Clip(host, 0, func() {
		for _, curve := range curves {
			var path ui.Path
			path.MoveTo(curve.Points[0].X, curve.Points[0].Y).
				CubeTo(curve.Points[1].X, curve.Points[1].Y,
					curve.Points[2].X, curve.Points[2].Y,
					curve.Points[3].X, curve.Points[3].Y)
			painter.StrokePath(&path, canvasEdgeStrokeWidth, color)
		}
	})
	return curves
}

func canvasDrawnCurveFor(
	edgeID string,
	from, to displayedCanvasBox,
	viewport service.Viewport,
	host ui.Rect,
) canvasDrawnCurve {
	startX := from.layoutBox.X + from.layoutBox.Width
	startY := from.layoutBox.Y + from.layoutBox.Height/2
	endX := to.layoutBox.X
	endY := to.layoutBox.Y + to.layoutBox.Height/2
	distance := endX - startX
	offset := canvasControlOffset(distance)
	transform := func(x, y float64) canvasDrawnPoint {
		return canvasDrawnPoint{
			X: host.X + float32(x*viewport.Zoom+viewport.X),
			Y: host.Y + float32(y*viewport.Zoom+viewport.Y),
		}
	}
	return canvasDrawnCurve{
		EdgeID: edgeID,
		Source: from.layoutBox.ID,
		Target: to.layoutBox.ID,
		Points: [4]canvasDrawnPoint{
			transform(startX, startY),
			transform(startX+offset, startY),
			transform(endX-offset, endY),
			transform(endX, endY),
		},
	}
}

func canvasDrawnCurveFinite(curve canvasDrawnCurve) bool {
	for _, point := range curve.Points {
		if !finiteCanvasBound(point.X) || !finiteCanvasBound(point.Y) {
			return false
		}
	}
	return true
}

func canvasControlOffset(distance float64) float64 {
	if distance >= 0 {
		return distance / 2
	}
	return 6.25 * math.Sqrt(-distance)
}

func (d *Desktop) recordCanvasDrawnCurves(curves []canvasDrawnCurve) {
	d.canvasDrawnMu.Lock()
	d.canvasDrawnCurves = append(d.canvasDrawnCurves[:0], curves...)
	d.canvasDrawnMu.Unlock()
}

func (d *Desktop) canvasDrawnCurveSnapshot() []canvasDrawnCurve {
	d.canvasDrawnMu.RLock()
	defer d.canvasDrawnMu.RUnlock()
	return append([]canvasDrawnCurve(nil), d.canvasDrawnCurves...)
}
