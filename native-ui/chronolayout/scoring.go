package chronolayout

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	bezierSampleSteps   = 64
	intersectionEpsilon = 1e-4
)

// ShapeScore is the lexicographic score used by component refinement.
type ShapeScore struct {
	Crossings     int     `json:"crossings"`
	SiblingSplits int     `json:"siblingSplits"`
	Span          float64 `json:"span"`
}

// CandidateEvent records a refinement proposal and its acceptance decision.
type CandidateEvent struct {
	Kind           string     `json:"kind"`
	Candidate      []Box      `json:"candidate"`
	CurrentScore   ShapeScore `json:"currentScore"`
	CandidateScore ShapeScore `json:"candidateScore"`
	Clearance      bool       `json:"clearance"`
	Accepted       bool       `json:"accepted"`
}

type scoreWorkBudget struct {
	remaining int
}

type curvePoint struct {
	x float64
	y float64
}

type curveBounds struct {
	minX float64
	maxX float64
	minY float64
	maxY float64
}

type lineSegment struct {
	first  curvePoint
	second curvePoint
	bounds curveBounds
}

type bezierCurve struct {
	source   string
	target   string
	points   []curvePoint
	segments []lineSegment
	bounds   curveBounds
	span     float64
}

type scoreEvaluator struct {
	edges      []Edge
	layers     map[string]float64
	curveCache map[string]bezierCurve
}

func newScoreEvaluator(edges []Edge, layers map[string]float64) *scoreEvaluator {
	return &scoreEvaluator{edges: edges, layers: layers, curveCache: make(map[string]bezierCurve)}
}

func (evaluator *scoreEvaluator) score(boxes []Box, budget *scoreWorkBudget) (ShapeScore, bool) {
	byID := make(map[string]Box, len(boxes))
	for _, box := range boxes {
		byID[box.ID] = box
	}
	curves := make([]bezierCurve, 0, len(evaluator.edges))
	for _, edge := range evaluator.edges {
		from, hasFrom := byID[edge.Source]
		to, hasTo := byID[edge.Target]
		if !hasFrom || !hasTo {
			continue
		}
		key := curveCacheKey(edge, from, to)
		curve, exists := evaluator.curveCache[key]
		if !exists {
			curve = buildSampledCurve(edge, from, to)
			evaluator.curveCache[key] = curve
		}
		curves = append(curves, curve)
	}
	crossings, ok := sampledCurveCrossings(curves, budget)
	if !ok {
		return ShapeScore{}, false
	}
	span := 0.0
	for _, curve := range curves {
		span += curve.span
	}
	return ShapeScore{
		Crossings: crossings, SiblingSplits: countSiblingSplits(boxes, evaluator.edges, evaluator.layers), Span: span,
	}, true
}

// ScoreChronologicalShape scores sampled rendered curves and sibling blocks.
func ScoreChronologicalShape(boxes []Box, edges []Edge, layers map[string]float64) (ShapeScore, error) {
	score, ok := newScoreEvaluator(edges, layers).score(boxes, nil)
	if !ok {
		return ShapeScore{}, errors.New("unbudgeted chronological scoring was interrupted")
	}
	return score, nil
}

func curveCacheKey(edge Edge, from, to Box) string {
	values := []string{
		edge.Source, edge.Target,
		formatNumber(from.X), formatNumber(from.Y), formatNumber(from.Width), formatNumber(from.Height),
		formatNumber(to.X), formatNumber(to.Y), formatNumber(to.Width), formatNumber(to.Height),
	}
	return strings.Join(values, "|")
}

func formatNumber(value float64) string {
	if value == 0 {
		return "0"
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func buildSampledCurve(edge Edge, from, to Box) bezierCurve {
	x1, y1 := from.X+from.Width, from.Y+from.Height/2
	x4, y4 := to.X, to.Y+to.Height/2
	control := math.Abs(x4-x1) / 2
	points := make([]curvePoint, bezierSampleSteps+1)
	for index := range points {
		t := float64(index) / bezierSampleSteps
		u := 1 - t
		points[index] = cubicPoint(
			curvePoint{x1, y1}, curvePoint{x1 + control, y1},
			curvePoint{x4 - control, y4}, curvePoint{x4, y4}, t, u,
		)
	}
	segments := make([]lineSegment, 0, bezierSampleSteps)
	for index := 1; index < len(points); index++ {
		segments = append(segments, makeLineSegment(points[index-1], points[index]))
	}
	sort.SliceStable(segments, func(i, j int) bool {
		if segments[i].bounds.minX != segments[j].bounds.minX {
			return segments[i].bounds.minX < segments[j].bounds.minX
		}
		return segments[i].bounds.minY < segments[j].bounds.minY
	})
	return bezierCurve{
		source: edge.Source, target: edge.Target,
		points: points, segments: segments, bounds: boundsOfPoints(points),
		span: math.Abs(y4 - y1),
	}
}

func cubicPoint(p0, p1, p2, p3 curvePoint, t, u float64) curvePoint {
	return curvePoint{
		x: u*u*u*p0.x + 3*u*u*t*p1.x + 3*u*t*t*p2.x + t*t*t*p3.x,
		y: u*u*u*p0.y + 3*u*u*t*p1.y + 3*u*t*t*p2.y + t*t*t*p3.y,
	}
}

func sampledCurveCrossings(curves []bezierCurve, budget *scoreWorkBudget) (int, bool) {
	crossings := 0
	for first := 0; first < len(curves); first++ {
		for second := first + 1; second < len(curves); second++ {
			if !consumeCrossingWork(budget) {
				return 0, false
			}
			a, b := curves[first], curves[second]
			if !overlapBounds(a.bounds, b.bounds) {
				continue
			}
			shared := sharedSampledHandles(a, b)
			intersects := false
			secondStart := 0
			for _, firstSegment := range a.segments {
				for secondStart < len(b.segments) && b.segments[secondStart].bounds.maxX < firstSegment.bounds.minX {
					if !consumeCrossingWork(budget) {
						return 0, false
					}
					secondStart++
				}
				for j := secondStart; j < len(b.segments) && b.segments[j].bounds.minX <= firstSegment.bounds.maxX; j++ {
					if !consumeCrossingWork(budget) {
						return 0, false
					}
					secondSegment := b.segments[j]
					if !overlapBounds(firstSegment.bounds, secondSegment.bounds) {
						continue
					}
					for _, point := range segmentIntersections(firstSegment.first, firstSegment.second, secondSegment.first, secondSegment.second) {
						sharedContact := false
						for _, handle := range shared {
							if distance(point, handle) <= intersectionEpsilon {
								sharedContact = true
								break
							}
						}
						if !sharedContact {
							intersects = true
							break
						}
					}
					if intersects {
						break
					}
				}
				if intersects {
					break
				}
			}
			if intersects {
				crossings++
			}
		}
	}
	return crossings, true
}

func consumeCrossingWork(budget *scoreWorkBudget) bool {
	if budget == nil {
		return true
	}
	if budget.remaining <= 0 {
		return false
	}
	budget.remaining--
	return true
}

func countSiblingSplits(boxes []Box, edges []Edge, layers map[string]float64) int {
	byLayer := make(map[float64][]Box)
	layerOrder := make([]float64, 0)
	seenLayer := make(map[float64]bool)
	for _, box := range boxes {
		layer, exists := layers[box.ID]
		if !exists {
			continue
		}
		if !seenLayer[layer] {
			seenLayer[layer] = true
			layerOrder = append(layerOrder, layer)
		}
		byLayer[layer] = append(byLayer[layer], box)
	}
	splits := 0
	for _, layer := range layerOrder {
		order := append([]Box(nil), byLayer[layer]...)
		sort.SliceStable(order, func(i, j int) bool { return order[i].Y < order[j].Y })
		indices := make(map[string]int, len(order))
		for index, box := range order {
			indices[box.ID] = index
		}
		children := make(map[string][]string)
		seenChildren := make(map[string]map[string]bool)
		for _, edge := range edges {
			if _, exists := indices[edge.Target]; !exists {
				continue
			}
			if seenChildren[edge.Source] == nil {
				seenChildren[edge.Source] = make(map[string]bool)
			}
			if !seenChildren[edge.Source][edge.Target] {
				seenChildren[edge.Source][edge.Target] = true
				children[edge.Source] = append(children[edge.Source], edge.Target)
			}
		}
		for _, targets := range children {
			positions := make([]int, 0, len(targets))
			for _, id := range targets {
				if index, exists := indices[id]; exists {
					positions = append(positions, index)
				}
			}
			if len(positions) > 1 {
				minimum, maximum := positions[0], positions[0]
				for _, position := range positions[1:] {
					minimum, maximum = min(minimum, position), max(maximum, position)
				}
				splits += maximum - minimum + 1 - len(positions)
			}
		}
	}
	return splits
}

func makeLineSegment(first, second curvePoint) lineSegment {
	return lineSegment{first: first, second: second, bounds: curveBounds{
		minX: math.Min(first.x, second.x), maxX: math.Max(first.x, second.x),
		minY: math.Min(first.y, second.y), maxY: math.Max(first.y, second.y),
	}}
}

func boundsOfPoints(points []curvePoint) curveBounds {
	box := curveBounds{minX: math.Inf(1), maxX: math.Inf(-1), minY: math.Inf(1), maxY: math.Inf(-1)}
	for _, point := range points {
		box.minX, box.maxX = math.Min(box.minX, point.x), math.Max(box.maxX, point.x)
		box.minY, box.maxY = math.Min(box.minY, point.y), math.Max(box.maxY, point.y)
	}
	return box
}

func overlapBounds(first, second curveBounds) bool {
	return first.minX <= second.maxX && second.minX <= first.maxX && first.minY <= second.maxY && second.minY <= first.maxY
}

func sharedSampledHandles(a, b bezierCurve) []curvePoint {
	shared := make([]curvePoint, 0, 4)
	add := func(same bool, first, second curvePoint) {
		if same && distance(first, second) <= intersectionEpsilon {
			shared = append(shared, first)
		}
	}
	add(a.source == b.source, a.points[0], b.points[0])
	add(a.target == b.target, a.points[len(a.points)-1], b.points[len(b.points)-1])
	add(a.target == b.source, a.points[len(a.points)-1], b.points[0])
	add(a.source == b.target, a.points[0], b.points[len(b.points)-1])
	return shared
}

func segmentIntersections(a, b, c, d curvePoint) []curvePoint {
	rx, ry, sx, sy := b.x-a.x, b.y-a.y, d.x-c.x, d.y-c.y
	denominator := crossProduct(rx, ry, sx, sy)
	qpx, qpy := c.x-a.x, c.y-a.y
	if math.Abs(denominator) > math.Nextafter(1, 2)-1 {
		t := crossProduct(qpx, qpy, sx, sy) / denominator
		u := crossProduct(qpx, qpy, rx, ry) / denominator
		if t >= 0 && t <= 1 && u >= 0 && u <= 1 {
			return []curvePoint{{x: a.x + t*rx, y: a.y + t*ry}}
		}
		return nil
	}
	if math.Abs(crossProduct(qpx, qpy, rx, ry)) > math.Nextafter(1, 2)-1 {
		return nil
	}
	lengthSquared := rx*rx + ry*ry
	if lengthSquared == 0 {
		if distance(a, c) <= intersectionEpsilon {
			return []curvePoint{a}
		}
		return nil
	}
	t0 := (qpx*rx + qpy*ry) / lengthSquared
	t1 := t0 + (sx*rx+sy*ry)/lengthSquared
	start := math.Max(0, math.Min(t0, t1))
	end := math.Min(1, math.Max(t0, t1))
	if start > end {
		return nil
	}
	first := curvePoint{x: a.x + start*rx, y: a.y + start*ry}
	if start == end {
		return []curvePoint{first}
	}
	return []curvePoint{first, {x: a.x + end*rx, y: a.y + end*ry}}
}

func crossProduct(ax, ay, bx, by float64) float64 { return ax*by - ay*bx }

func distance(a, b curvePoint) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }
