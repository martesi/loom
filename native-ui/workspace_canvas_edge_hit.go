package nativeui

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
)

// React Flow uses a 20-unit invisible stroke around the painted Bezier.
const canvasEdgeHitRadius = 10

func nearestCanvasEdge(curves []canvasDrawnCurve, position ui.Point, zoom float64) int64 {
	radius := canvasEdgeHitRadius * zoom
	best := radius * radius
	var picked int64
	// On exact ties, the later painted path wins, as it does in the SVG.
	for i := len(curves) - 1; i >= 0; i-- {
		curve := curves[i]
		distance := distanceFromCanvasCubicSquared(curve.Points, position, best, 12)
		if distance > best || distance == best && picked != 0 {
			continue
		}
		id, err := strconv.ParseInt(curve.EdgeID, 10, 64)
		if err == nil && id > 0 {
			best, picked = distance, id
		}
	}
	return picked
}

func distanceFromCanvasCubicSquared(curve [4]canvasDrawnPoint, p ui.Point, limit float64, depth int) float64 {
	minX, minY, maxX, maxY := canvasEdgeControlBounds(curve)
	dx := float64(p.X) - float64(min(max(p.X, minX), maxX))
	dy := float64(p.Y) - float64(min(max(p.Y, minY), maxY))
	if dx*dx+dy*dy > limit {
		return math.Inf(1)
	}
	if depth == 0 || canvasEdgeIsFlat(curve) {
		return distanceFromCanvasSegmentSquared(curve[0], curve[3], p.X, p.Y)
	}
	lo, hi := splitCanvasEdge(curve)
	left := distanceFromCanvasCubicSquared(lo, p, limit, depth-1)
	right := distanceFromCanvasCubicSquared(hi, p, min(limit, left), depth-1)
	return min(left, right)
}

func canvasEdgeControlBounds(curve [4]canvasDrawnPoint) (minX, minY, maxX, maxY float32) {
	minX, minY, maxX, maxY = curve[0].X, curve[0].Y, curve[0].X, curve[0].Y
	for _, point := range curve[1:] {
		minX, minY = min(minX, point.X), min(minY, point.Y)
		maxX, maxY = max(maxX, point.X), max(maxY, point.Y)
	}
	return
}

func canvasEdgeIsFlat(curve [4]canvasDrawnPoint) bool {
	a, b, c, d := curve[0], curve[1], curve[2], curve[3]
	// Quarter-pixel flattening also handles control points that double back.
	const toleranceSquared = 0.25 * 0.25
	return distanceFromCanvasSegmentSquared(a, d, b.X, b.Y) <= toleranceSquared &&
		distanceFromCanvasSegmentSquared(a, d, c.X, c.Y) <= toleranceSquared
}

func splitCanvasEdge(curve [4]canvasDrawnPoint) (lo, hi [4]canvasDrawnPoint) {
	a, b, c, d := curve[0], curve[1], curve[2], curve[3]
	ab, bc, cd := canvasEdgeMidpoint(a, b), canvasEdgeMidpoint(b, c), canvasEdgeMidpoint(c, d)
	leftControl, rightControl := canvasEdgeMidpoint(ab, bc), canvasEdgeMidpoint(bc, cd)
	mid := canvasEdgeMidpoint(leftControl, rightControl)
	return [4]canvasDrawnPoint{a, ab, leftControl, mid}, [4]canvasDrawnPoint{mid, rightControl, cd, d}
}

func canvasEdgeMidpoint(a, b canvasDrawnPoint) canvasDrawnPoint {
	return canvasDrawnPoint{X: a.X/2 + b.X/2, Y: a.Y/2 + b.Y/2}
}

func distanceFromCanvasSegmentSquared(a, b canvasDrawnPoint, x, y float32) float64 {
	dx, dy := float64(b.X)-float64(a.X), float64(b.Y)-float64(a.Y)
	tx, ty := float64(x)-float64(a.X), float64(y)-float64(a.Y)
	if length := dx*dx + dy*dy; length > 0 {
		fraction := min(max((tx*dx+ty*dy)/length, 0), 1)
		tx, ty = tx-fraction*dx, ty-fraction*dy
	}
	return tx*tx + ty*ty
}
