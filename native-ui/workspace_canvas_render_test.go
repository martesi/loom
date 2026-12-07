package nativeui

import (
	"image"
	"image/color"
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
	cardBounds := make(map[string]ui.Rect, len(fixture.input.Nodes))
	for _, node := range fixture.input.Nodes {
		image := findCanvasImage(t, desktop.workspace.Canvas, fixture.ids[node.ID+".png"])
		card := nativeCanvasCardBounds(t, tester, image)
		assertNativeCardMatchesCanvasGeometry(t, card, host.Bounds, desktop.workspace.Viewport, image)
		cardBounds[node.ID] = card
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
		assertNativeCurveMatchesNodeBounds(t, host.Bounds, desktop.workspace.Viewport,
			curve, source, target, cardBounds[edge.Source], cardBounds[edge.Target])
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
	assertNativeCanvasPixels(t, tester.Image(), host.Bounds, cardBounds, curves)
}

func assertNativeCurveMatchesNodeBounds(
	t *testing.T,
	host ui.Rect,
	viewport service.Viewport,
	curve canvasDrawnCurve,
	source, target service.ImageInfo,
	sourceCard, targetCard ui.Rect,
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
	if !nativePointMatches(canvasSourceRightMiddle(sourceCard), curve.Points[0]) {
		t.Errorf("MoveTo start %v does not meet source card right-middle edge %v", curve.Points[0], sourceCard)
	}
	if !nativePointMatches(canvasTargetLeftMiddle(targetCard), curve.Points[3]) {
		t.Errorf("CubeTo endpoint %v does not meet target card left-middle edge %v", curve.Points[3], targetCard)
	}
}

func nativeCanvasCardBounds(t *testing.T, tester *ui.Tester, image service.ImageInfo) ui.Rect {
	t.Helper()
	label := image.FileName + " · " + strconv.FormatInt(image.ID, 10)
	card, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || card.Offscreen {
		t.Fatalf("placed canvas node %q is not visible as an accessible button: card=%#v found=%v", label, card, found)
	}
	return card.Bounds
}

func assertNativeCardMatchesCanvasGeometry(
	t *testing.T,
	card, host ui.Rect,
	viewport service.Viewport,
	image service.ImageInfo,
) {
	t.Helper()
	width, height := displayedCanvasSize(image)
	want := ui.Rect{
		X: host.X + float32(image.CanvasX*viewport.Zoom+viewport.X),
		Y: host.Y + float32(image.CanvasY*viewport.Zoom+viewport.Y),
		W: float32(width * viewport.Zoom),
		H: float32(height * viewport.Zoom),
	}
	if !nativeRectsMatch(card, want) {
		t.Errorf("live card %q bounds = %#v, want canvas geometry %#v", image.FileName, card, want)
	}
}

func nativeRectsMatch(a, b ui.Rect) bool {
	return math.Abs(float64(a.X-b.X)) <= 0.05 && math.Abs(float64(a.Y-b.Y)) <= 0.05 &&
		math.Abs(float64(a.W-b.W)) <= 0.05 && math.Abs(float64(a.H-b.H)) <= 0.05
}

func nativePointMatches(want, got canvasDrawnPoint) bool {
	return math.Abs(float64(want.X-got.X)) <= 0.05 && math.Abs(float64(want.Y-got.Y)) <= 0.05
}

func canvasSourceRightMiddle(rect ui.Rect) canvasDrawnPoint {
	return canvasDrawnPoint{X: rect.X + rect.W, Y: rect.Y + rect.H/2}
}

func canvasTargetLeftMiddle(rect ui.Rect) canvasDrawnPoint {
	return canvasDrawnPoint{X: rect.X, Y: rect.Y + rect.H/2}
}

func captureNativeCanvasCardBounds(t *testing.T, desktop *Desktop, tester *ui.Tester, fixture nativeArrangeFixture) map[string]ui.Rect {
	t.Helper()
	positions := make(map[string]ui.Rect, len(fixture.input.Nodes))
	if desktop.workspace == nil || desktop.workspace.Canvas == nil {
		t.Fatal("cannot capture native card bounds without a live canvas")
	}
	for _, node := range fixture.input.Nodes {
		image := findCanvasImage(t, desktop.workspace.Canvas, fixture.ids[node.ID+".png"])
		positions[node.ID] = nativeCanvasCardBounds(t, tester, image)
	}
	return positions
}

func assertNativeArrangeMovedLiveCards(t *testing.T, before, after map[string]ui.Rect) {
	t.Helper()
	if len(before) == 0 || len(before) != len(after) {
		t.Fatalf("live card count changed during Arrange: before=%d after=%d", len(before), len(after))
	}
	moved := 0
	for id, first := range before {
		second, found := after[id]
		if !found {
			t.Errorf("live card %q disappeared after Arrange", id)
			continue
		}
		if math.Abs(float64(first.X-second.X)) > 0.05 || math.Abs(float64(first.Y-second.Y)) > 0.05 {
			moved++
		}
	}
	if moved == 0 {
		t.Fatalf("Arrange changed no live card positions: before=%#v after=%#v", before, after)
	}
}

func assertNativeCardBoundsEqual(t *testing.T, before, after map[string]ui.Rect) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("repeat Arrange changed live card count: %d→%d", len(before), len(after))
	}
	for id, first := range before {
		second, found := after[id]
		if !found || !nativeRectsMatch(first, second) {
			t.Errorf("repeat Arrange changed live card %q bounds: first=%#v second=%#v found=%v", id, first, second, found)
		}
	}
}

func assertNativeCanvasPixels(
	t *testing.T,
	frame *image.RGBA,
	host ui.Rect,
	cards map[string]ui.Rect,
	curves []canvasDrawnCurve,
) {
	t.Helper()
	if frame == nil || frame.Bounds().Empty() {
		t.Fatal("native canvas produced no tester image")
	}
	background := mostCommonCanvasPixel(frame, host, cards)
	for id, card := range cards {
		if canvasPixelsDifferFrom(frame, card, background) < 20 {
			t.Errorf("tester image does not show positioned card %q at %#v", id, card)
		}
	}
	for _, curve := range curves {
		if !nativeCurveHasVisiblePixels(frame, host, cards, curve, background) {
			t.Errorf("tester image does not show rendered Bezier edge %s (%s→%s)", curve.EdgeID, curve.Source, curve.Target)
		}
	}
}

func mostCommonCanvasPixel(frame *image.RGBA, host ui.Rect, cards map[string]ui.Rect) color.RGBA {
	counts := make(map[color.RGBA]int)
	left, top, right, bottom := clippedCanvasBounds(frame, host)
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			if insideCanvasCard(cards, float32(x)+0.5, float32(y)+0.5, 0) {
				continue
			}
			counts[frame.RGBAAt(x, y)]++
		}
	}
	var background color.RGBA
	maximum := 0
	for pixel, count := range counts {
		if count > maximum {
			background, maximum = pixel, count
		}
	}
	return background
}

func clippedCanvasBounds(frame *image.RGBA, bounds ui.Rect) (int, int, int, int) {
	return max(frame.Bounds().Min.X, int(math.Floor(float64(bounds.X)))),
		max(frame.Bounds().Min.Y, int(math.Floor(float64(bounds.Y)))),
		min(frame.Bounds().Max.X, int(math.Ceil(float64(bounds.X+bounds.W)))),
		min(frame.Bounds().Max.Y, int(math.Ceil(float64(bounds.Y+bounds.H))))
}

func canvasPixelsDifferFrom(frame *image.RGBA, card ui.Rect, background color.RGBA) int {
	left, top, right, bottom := clippedCanvasBounds(frame, card)
	different := 0
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			if frame.RGBAAt(x, y) != background {
				different++
			}
		}
	}
	return different
}

func nativeCurveHasVisiblePixels(
	frame *image.RGBA,
	host ui.Rect,
	cards map[string]ui.Rect,
	curve canvasDrawnCurve,
	background color.RGBA,
) bool {
	for step := 1; step < 40; step++ {
		point := nativeBezierPoint(curve.Points, float64(step)/40)
		if point.X < host.X || point.Y < host.Y || point.X >= host.X+host.W || point.Y >= host.Y+host.H ||
			insideCanvasCard(cards, point.X, point.Y, 3) {
			continue
		}
		centerX, centerY := int(math.Round(float64(point.X))), int(math.Round(float64(point.Y)))
		for y := centerY - 2; y <= centerY+2; y++ {
			for x := centerX - 2; x <= centerX+2; x++ {
				if frame.Bounds().Min.X <= x && x < frame.Bounds().Max.X &&
					frame.Bounds().Min.Y <= y && y < frame.Bounds().Max.Y && frame.RGBAAt(x, y) != background {
					return true
				}
			}
		}
	}
	return false
}

func nativeBezierPoint(points [4]canvasDrawnPoint, t float64) canvasDrawnPoint {
	u := 1 - t
	blend := func(a, b, c, d float32) float32 {
		return float32(u*u*u*float64(a) + 3*u*u*t*float64(b) + 3*u*t*t*float64(c) + t*t*t*float64(d))
	}
	return canvasDrawnPoint{
		X: blend(points[0].X, points[1].X, points[2].X, points[3].X),
		Y: blend(points[0].Y, points[1].Y, points[2].Y, points[3].Y),
	}
}

func insideCanvasCard(cards map[string]ui.Rect, x, y, margin float32) bool {
	for _, card := range cards {
		if x >= card.X-margin && x <= card.X+card.W+margin &&
			y >= card.Y-margin && y <= card.Y+card.H+margin {
			return true
		}
	}
	return false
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
