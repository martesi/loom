package chronolayout

import (
	"errors"
	"math"
)

const (
	oracleDefaultTolerance = 1e-4
	oracleStepLimit        = 1_000_000
)

type cubicBezier [4]curvePoint

type renderedBezierCurve struct {
	source string
	target string
	curve  cubicBezier
	start  curvePoint
	end    curvePoint
}

// RenderedBezierCrossings independently checks rendered edge curves by recursive subdivision.
func RenderedBezierCrossings(boxes []Box, edges []Edge, tolerance float64) (int, error) {
	if tolerance == 0 {
		tolerance = oracleDefaultTolerance
	}
	if !finite(tolerance) || tolerance <= 0 {
		return 0, errors.New("invalid Bezier tolerance")
	}
	byID := make(map[string]Box, len(boxes))
	for _, box := range boxes {
		byID[box.ID] = box
	}
	curves := make([]renderedBezierCurve, 0, len(edges))
	for _, edge := range edges {
		from, hasFrom := byID[edge.Source]
		to, hasTo := byID[edge.Target]
		if !hasFrom || !hasTo {
			continue
		}
		curves = append(curves, renderedBezierCurveFor(edge, from, to))
	}
	crossings := 0
	for first := 0; first < len(curves); first++ {
		for second := first + 1; second < len(curves); second++ {
			a, b := curves[first], curves[second]
			shared := sharedRenderedEndpoints(a, b)
			intersects, err := cubicPairIntersects(a.curve, b.curve, shared, tolerance)
			if err != nil {
				return 0, err
			}
			if intersects {
				crossings++
			}
		}
	}
	return crossings, nil
}

func renderedBezierCurveFor(edge Edge, from, to Box) renderedBezierCurve {
	start := curvePoint{x: from.X + from.Width, y: from.Y + from.Height/2}
	end := curvePoint{x: to.X, y: to.Y + to.Height/2}
	offset := renderedControlOffset(end.x - start.x)
	return renderedBezierCurve{
		source: edge.Source, target: edge.Target, start: start, end: end,
		curve: cubicBezier{
			start,
			{x: start.x + offset, y: start.y},
			{x: end.x - offset, y: end.y},
			end,
		},
	}
}

func renderedControlOffset(distance float64) float64 {
	if distance >= 0 {
		return distance / 2
	}
	return 0.25 * 25 * math.Sqrt(-distance)
}

func sharedRenderedEndpoints(a, b renderedBezierCurve) []curvePoint {
	shared := make([]curvePoint, 0, 4)
	add := func(same bool, first, second curvePoint) {
		if same && distance(first, second) <= 1e-7 {
			shared = append(shared, first)
		}
	}
	add(a.source == b.source, a.start, b.start)
	add(a.target == b.target, a.end, b.end)
	add(a.source == b.target, a.start, b.end)
	add(a.target == b.source, a.end, b.start)
	return shared
}

func cubicPairIntersects(first, second cubicBezier, shared []curvePoint, tolerance float64) (bool, error) {
	type pair struct{ first, second cubicBezier }
	stack := []pair{{first, second}}
	steps := 0
	for len(stack) > 0 {
		steps++
		if steps > oracleStepLimit {
			return false, errors.New("Bezier intersection oracle exceeded subdivision cap")
		}
		last := len(stack) - 1
		candidate := stack[last]
		stack = stack[:last]
		boundsA, boundsB := controlBounds(candidate.first), controlBounds(candidate.second)
		if !overlapBounds(boundsA, boundsB) {
			continue
		}
		sharedContact := false
		for _, point := range shared {
			if pointInside(boundsA, point, 1e-3) && pointInside(boundsB, point, 1e-3) {
				sharedContact = true
				break
			}
		}
		if sharedContact {
			continue
		}
		if maxBoundsSize(boundsA) <= tolerance && maxBoundsSize(boundsB) <= tolerance {
			return true, nil
		}
		if maxBoundsSize(boundsA) >= maxBoundsSize(boundsB) {
			left, right := splitBezier(candidate.first)
			stack = append(stack, pair{right, candidate.second}, pair{left, candidate.second})
		} else {
			left, right := splitBezier(candidate.second)
			stack = append(stack, pair{candidate.first, right}, pair{candidate.first, left})
		}
	}
	return false, nil
}

func splitBezier(curve cubicBezier) (cubicBezier, cubicBezier) {
	p01 := midpoint(curve[0], curve[1])
	p12 := midpoint(curve[1], curve[2])
	p23 := midpoint(curve[2], curve[3])
	p012 := midpoint(p01, p12)
	p123 := midpoint(p12, p23)
	p0123 := midpoint(p012, p123)
	return cubicBezier{curve[0], p01, p012, p0123}, cubicBezier{p0123, p123, p23, curve[3]}
}

func midpoint(first, second curvePoint) curvePoint {
	return curvePoint{x: (first.x + second.x) / 2, y: (first.y + second.y) / 2}
}

func controlBounds(curve cubicBezier) curveBounds { return boundsOfPoints(curve[:]) }

func maxBoundsSize(bounds curveBounds) float64 {
	return math.Max(bounds.maxX-bounds.minX, bounds.maxY-bounds.minY)
}

func pointInside(bounds curveBounds, point curvePoint, margin float64) bool {
	return bounds.minX >= point.x-margin && bounds.maxX <= point.x+margin &&
		bounds.minY >= point.y-margin && bounds.maxY <= point.y+margin
}
