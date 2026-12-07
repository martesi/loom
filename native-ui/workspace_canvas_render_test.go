package nativeui

import (
	"math"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func assertNativeRenderedCurves(t *testing.T, desktop *Desktop, tester *ui.Tester, fixture nativeArrangeFixture) {
	t.Helper()
	tester.Frame()
	curves := desktop.canvasDrawnCurveSnapshot()
	if len(curves) != len(fixture.input.Edges) {
		t.Fatalf("canvas renderer drew %d cubic edges, want %d: %#v", len(curves), len(fixture.input.Edges), curves)
	}
	host, found := tester.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found || host.Bounds.W <= 0 || host.Bounds.H <= 0 {
		t.Fatalf("Canvas viewport is missing while validating rendered edges: %#v found=%v", host, found)
	}
	if desktop.workspace == nil || desktop.workspace.Canvas == nil {
		t.Fatal("Canvas workspace was cleared while validating its rendered edges")
	}
	images := make(map[int64]service.ImageInfo, len(desktop.workspace.Canvas.Images))
	for _, image := range desktop.workspace.Canvas.Images {
		images[image.ID] = image
	}
	wantEdges := make(map[string]chronolayout.Edge, len(fixture.input.Edges))
	for _, edge := range fixture.input.Edges {
		source := strconv.FormatInt(fixture.ids[edge.Source+".png"], 10)
		target := strconv.FormatInt(fixture.ids[edge.Target+".png"], 10)
		wantEdges[source+"\x00"+target] = edge
	}
	for _, curve := range curves {
		key := curve.Source + "\x00" + curve.Target
		edge, edgeFound := wantEdges[key]
		if !edgeFound {
			t.Errorf("renderer drew unknown or duplicate curve %s→%s", curve.Source, curve.Target)
			continue
		}
		delete(wantEdges, key)
		source, sourceFound := images[fixture.ids[edge.Source+".png"]]
		target, targetFound := images[fixture.ids[edge.Target+".png"]]
		if !sourceFound || !targetFound || !source.Placed || !target.Placed {
			t.Errorf("rendered edge %s has an unplaced endpoint: source=%#v target=%#v", edge.ID, source, target)
			continue
		}
		assertNativeCurveMatchesNodeBounds(t, tester, host.Bounds, desktop.workspace.Viewport, curve, source, target)
	}
	if len(wantEdges) != 0 {
		t.Errorf("renderer omitted edge endpoints: %#v", wantEdges)
	}
	if crossings := recordedNativeBezierCrossings(curves); crossings != 0 {
		t.Fatalf("independent oracle found %d crossings in the cubic paths actually drawn by MyGo: %#v", crossings, curves)
	}
	boxes := make([]chronolayout.Box, 0, len(fixture.input.Nodes))
	for _, node := range fixture.input.Nodes {
		image := findCanvasImage(t, desktop.workspace.Canvas, fixture.ids[node.ID+".png"])
		width, height := displayedCanvasSize(image)
		boxes = append(boxes, chronolayout.Box{
			ID: node.ID, Width: width, Height: height, X: image.CanvasX, Y: image.CanvasY,
		})
	}
	if crossings, err := chronolayout.RenderedBezierCrossings(boxes, fixture.input.Edges, 0); err != nil || crossings != 0 {
		t.Fatalf("layout's independent React Flow curve oracle found %d crossings, err=%v boxes=%#v edges=%#v",
			crossings, err, boxes, fixture.input.Edges)
	}
}

func assertNativeCurveMatchesNodeBounds(
	t *testing.T,
	tester *ui.Tester,
	host ui.Rect,
	viewport service.Viewport,
	curve canvasDrawnCurve,
	source, target service.ImageInfo,
) {
	t.Helper()
	sourceWidth, sourceHeight := displayedCanvasSize(source)
	_, targetHeight := displayedCanvasSize(target)
	startX := source.CanvasX + sourceWidth
	startY := source.CanvasY + sourceHeight/2
	endX := target.CanvasX
	endY := target.CanvasY + targetHeight/2
	offset := canvasControlOffset(endX - startX)
	world := [4][2]float64{
		{startX, startY},
		{startX + offset, startY},
		{endX - offset, endY},
		{endX, endY},
	}
	for index, point := range curve.Points {
		wantX := host.X + float32(world[index][0]*viewport.Zoom+viewport.X)
		wantY := host.Y + float32(world[index][1]*viewport.Zoom+viewport.Y)
		if math.Abs(float64(point.X-wantX)) > 0.05 || math.Abs(float64(point.Y-wantY)) > 0.05 {
			t.Errorf("rendered cubic point %d = (%g,%g), want (%g,%g) from canvas node bounds",
				index, point.X, point.Y, wantX, wantY)
		}
	}
	label := source.FileName + " · " + strconv.FormatInt(source.ID, 10)
	card, found := tester.AccessByRole(ui.RoleButton, label)
	if !found {
		t.Errorf("placed canvas node %q is not exposed as an accessible button", label)
		return
	}
	wantWidth := float32(sourceWidth * viewport.Zoom)
	wantHeight := float32(sourceHeight * viewport.Zoom)
	if math.Abs(float64(card.Bounds.W-wantWidth)) > 0.05 || math.Abs(float64(card.Bounds.H-wantHeight)) > 0.05 {
		t.Errorf("rendered node %q size = %.2f×%.2f, want stored dimensions at zoom %.2f×: %.2f×%.2f",
			label, card.Bounds.W, card.Bounds.H, viewport.Zoom, wantWidth, wantHeight)
	}
}

func recordedNativeBezierCrossings(curves []canvasDrawnCurve) int {
	crossings := 0
	for first := 0; first < len(curves); first++ {
		for second := first + 1; second < len(curves); second++ {
			shared := sharedNativeCurveEndpoints(curves[first], curves[second])
			if nativeCubicPairIntersects(curves[first].Points, curves[second].Points, shared, 1e-4) {
				crossings++
			}
		}
	}
	return crossings
}

type nativeOraclePoint struct {
	x float64
	y float64
}

func sharedNativeCurveEndpoints(first, second canvasDrawnCurve) []nativeOraclePoint {
	shared := make([]nativeOraclePoint, 0, 2)
	add := func(sameNode bool, a, b canvasDrawnPoint) {
		if sameNode && math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y)) <= 1e-4 {
			shared = append(shared, nativeOraclePoint{x: float64(a.X), y: float64(a.Y)})
		}
	}
	add(first.Source == second.Source, first.Points[0], second.Points[0])
	add(first.Target == second.Target, first.Points[3], second.Points[3])
	add(first.Source == second.Target, first.Points[0], second.Points[3])
	add(first.Target == second.Source, first.Points[3], second.Points[0])
	return shared
}

type nativeCubicBounds struct {
	minX float64
	maxX float64
	minY float64
	maxY float64
}

type nativeCubicPair struct {
	first  [4]nativeOraclePoint
	second [4]nativeOraclePoint
}

func nativeCubicPairIntersects(
	first, second [4]canvasDrawnPoint,
	shared []nativeOraclePoint,
	tolerance float64,
) bool {
	convert := func(curve [4]canvasDrawnPoint) [4]nativeOraclePoint {
		return [4]nativeOraclePoint{
			{x: float64(curve[0].X), y: float64(curve[0].Y)},
			{x: float64(curve[1].X), y: float64(curve[1].Y)},
			{x: float64(curve[2].X), y: float64(curve[2].Y)},
			{x: float64(curve[3].X), y: float64(curve[3].Y)},
		}
	}
	stack := []nativeCubicPair{{first: convert(first), second: convert(second)}}
	steps := 0
	for len(stack) > 0 {
		steps++
		if steps > 1_000_000 {
			return true
		}
		pair := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		boundsA, boundsB := nativeCubicControlBounds(pair.first), nativeCubicControlBounds(pair.second)
		if !nativeCubicBoundsOverlap(boundsA, boundsB) {
			continue
		}
		sharedOnly := false
		for _, point := range shared {
			if nativeCubicBoundsNear(boundsA, point, 1e-3) && nativeCubicBoundsNear(boundsB, point, 1e-3) {
				sharedOnly = true
				break
			}
		}
		if sharedOnly {
			continue
		}
		if nativeCubicBoundsSize(boundsA) <= tolerance && nativeCubicBoundsSize(boundsB) <= tolerance {
			return true
		}
		if nativeCubicBoundsSize(boundsA) >= nativeCubicBoundsSize(boundsB) {
			left, right := splitNativeCubic(pair.first)
			stack = append(stack, nativeCubicPair{first: right, second: pair.second}, nativeCubicPair{first: left, second: pair.second})
		} else {
			left, right := splitNativeCubic(pair.second)
			stack = append(stack, nativeCubicPair{first: pair.first, second: right}, nativeCubicPair{first: pair.first, second: left})
		}
	}
	return false
}

func nativeCubicControlBounds(curve [4]nativeOraclePoint) nativeCubicBounds {
	bounds := nativeCubicBounds{
		minX: curve[0].x, maxX: curve[0].x,
		minY: curve[0].y, maxY: curve[0].y,
	}
	for _, point := range curve[1:] {
		bounds.minX = math.Min(bounds.minX, point.x)
		bounds.maxX = math.Max(bounds.maxX, point.x)
		bounds.minY = math.Min(bounds.minY, point.y)
		bounds.maxY = math.Max(bounds.maxY, point.y)
	}
	return bounds
}

func nativeCubicBoundsOverlap(a, b nativeCubicBounds) bool {
	return a.minX <= b.maxX && b.minX <= a.maxX && a.minY <= b.maxY && b.minY <= a.maxY
}

func nativeCubicBoundsNear(bounds nativeCubicBounds, point nativeOraclePoint, margin float64) bool {
	return bounds.minX >= point.x-margin && bounds.maxX <= point.x+margin &&
		bounds.minY >= point.y-margin && bounds.maxY <= point.y+margin
}

func nativeCubicBoundsSize(bounds nativeCubicBounds) float64 {
	return math.Max(bounds.maxX-bounds.minX, bounds.maxY-bounds.minY)
}

func splitNativeCubic(curve [4]nativeOraclePoint) ([4]nativeOraclePoint, [4]nativeOraclePoint) {
	mid := func(a, b nativeOraclePoint) nativeOraclePoint {
		return nativeOraclePoint{x: (a.x + b.x) / 2, y: (a.y + b.y) / 2}
	}
	p01, p12, p23 := mid(curve[0], curve[1]), mid(curve[1], curve[2]), mid(curve[2], curve[3])
	p012, p123 := mid(p01, p12), mid(p12, p23)
	p0123 := mid(p012, p123)
	return [4]nativeOraclePoint{curve[0], p01, p012, p0123}, [4]nativeOraclePoint{p0123, p123, p23, curve[3]}
}
