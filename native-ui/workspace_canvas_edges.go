package nativeui

import (
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasDrawnPoint struct {
	X float32
	Y float32
}

// canvasDrawnCurve holds the four points of a Canvas relationship cubic.
type canvasDrawnCurve struct {
	EdgeID                 string
	Source                 string
	Target                 string
	sourceName, targetName string
	Points                 [4]canvasDrawnPoint
}

func canvasDrawnCurves(
	host ui.Rect,
	boxes []displayedCanvasBox,
	relationships []service.RelationshipInfo,
	viewport service.Viewport,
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
	return curves
}

func drawCanvasEdges(painter *ui.Painter, host ui.Rect, curves []canvasDrawnCurve, selectedIDs []int64, zoom float32, theme *ui.Theme) {
	selected := make(map[string]bool, len(selectedIDs))
	for _, id := range selectedIDs {
		selected[strconv.FormatInt(id, 10)] = true
	}
	painter.Clip(host, 0, func() {
		for _, curve := range curves {
			width, color := 2*zoom, s.RGB(0, 103, 198)
			if selected[curve.EdgeID] {
				width, color = 3*zoom, theme.Text
			}
			if !canvasEdgeMayPaint(curve.Points, host, width, painter.Scale()) {
				continue
			}
			points := offsetCanvasCurve(curve, host).Points
			var path ui.Path
			path.MoveTo(points[0].X, points[0].Y).
				CubeTo(points[1].X, points[1].Y, points[2].X, points[2].Y, points[3].X, points[3].Y)
			painter.StrokePath(&path, width, color)
			drawCanvasEdgeArrow(painter, points, width, color)
		}
	})
}

// A cubic stays inside its control hull, even when both ends are offscreen.
// Keep the shared curves for hit testing and keyboard access; only skip paint.
// Points are host-local. The arrow's farthest corner plus its round stroke is
// (hypot(5,4)+0.5)*12.5/20 < 5 stroke widths. Allow two device pixels for AA.
func canvasEdgeMayPaint(points [4]canvasDrawnPoint, host ui.Rect, stroke, scale float32) bool {
	if scale <= 0 {
		return true
	}
	minX, minY, maxX, maxY := canvasEdgeControlBounds(points)
	pad := 5*stroke + 2/scale
	return maxX >= -pad && minX <= host.W+pad && maxY >= -pad && minY <= host.H+pad
}

// The shared frame curves use Canvas-local coordinates for keyboard anchors.
func offsetCanvasCurve(curve canvasDrawnCurve, host ui.Rect) canvasDrawnCurve {
	for i := range curve.Points {
		curve.Points[i].X += host.X
		curve.Points[i].Y += host.Y
	}
	return curve
}

func drawCanvasEdgeArrow(painter *ui.Painter, points [4]canvasDrawnPoint, width float32, color s.Color) {
	target := points[3]
	for i := 2; i >= 0; i-- {
		dx, dy := float64(target.X)-float64(points[i].X), float64(target.Y)-float64(points[i].Y)
		if length := math.Hypot(dx, dy); length > 0 {
			x, y := float32(dx/length), float32(dy/length)
			// React Flow's ArrowClosed uses stroke-width units and maps
			// (-5, ±4) through a 20-unit viewBox into a 12.5-unit marker.
			markerScale := width * 12.5 / 20
			lateral := 4 * markerScale
			baseX, baseY := target.X-5*markerScale*x, target.Y-5*markerScale*y
			var arrow ui.Path
			arrow.MoveTo(target.X, target.Y).
				LineTo(baseX-lateral*y, baseY+lateral*x).
				LineTo(baseX+lateral*y, baseY-lateral*x).
				Close()
			painter.FillPath(&arrow, color)
			painter.StrokePath(&arrow, markerScale, color)
			return
		}
	}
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
		EdgeID:     edgeID,
		Source:     from.layoutBox.ID,
		Target:     to.layoutBox.ID,
		sourceName: from.item.FileName,
		targetName: to.item.FileName,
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
