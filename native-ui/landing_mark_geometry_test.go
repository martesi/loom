package nativeui

import (
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type svgMarkDocument struct {
	ViewBox  string           `xml:"viewBox,attr"`
	Elements []svgMarkElement `xml:",any"`
}

type svgMarkElement struct {
	XMLName       xml.Name
	X             string `xml:"x,attr"`
	Y             string `xml:"y,attr"`
	Width         string `xml:"width,attr"`
	Height        string `xml:"height,attr"`
	Rx            string `xml:"rx,attr"`
	Cx            string `xml:"cx,attr"`
	Cy            string `xml:"cy,attr"`
	Radius        string `xml:"r,attr"`
	Fill          string `xml:"fill,attr"`
	Stroke        string `xml:"stroke,attr"`
	StrokeWidth   string `xml:"stroke-width,attr"`
	StrokeOpacity string `xml:"stroke-opacity,attr"`
}

type landingMarkGeometry struct {
	viewBoxWidth, viewBoxHeight float64
	rectX, rectY                float64
	rectWidth, rectHeight       float64
	cornerRadius                float64
	fill                        color.RGBA
	rings                       []landingMarkRing
}

type landingMarkRing struct {
	cx, cy, radius float64
	strokeWidth    float64
	strokeOpacity  float64
	stroke         color.RGBA
}

type landingMarkRingProbes struct {
	center       image.Point
	strokePoints []image.Point
	strokeColor  color.RGBA
}

type landingMarkProbePlan struct {
	size             int
	scale            float64
	edgePoints       []image.Point
	surfacePoints    []image.Point
	cornerPoints     []image.Point
	insideCorners    []image.Point
	basePoint        image.Point
	rings            []landingMarkRingProbes
	featureOnlyRings bool // At 26px, only a visible source-derived witness is stable.
}

func loadLandingMarkGeometry(t *testing.T) landingMarkGeometry {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "build", "appicon.icon", "Assets", "loom-mark.svg"))
	if err != nil {
		t.Fatalf("read tracked Wails Loom mark geometry: %v", err)
	}
	var document svgMarkDocument
	if err := xml.Unmarshal(source, &document); err != nil {
		t.Fatalf("parse tracked landing mark geometry: %v", err)
	}
	viewBox := strings.Fields(document.ViewBox)
	if len(viewBox) != 4 {
		t.Fatalf("landing mark viewBox = %q, want four coordinates", document.ViewBox)
	}
	viewBoxX := parseLandingMarkNumber(t, "viewBox x", viewBox[0])
	viewBoxY := parseLandingMarkNumber(t, "viewBox y", viewBox[1])
	geometry := landingMarkGeometry{
		viewBoxWidth:  parseLandingMarkNumber(t, "viewBox width", viewBox[2]),
		viewBoxHeight: parseLandingMarkNumber(t, "viewBox height", viewBox[3]),
	}
	if viewBoxX != 0 || viewBoxY != 0 || geometry.viewBoxWidth <= 0 || geometry.viewBoxHeight <= 0 || geometry.viewBoxWidth != geometry.viewBoxHeight {
		t.Fatalf("landing mark viewBox must be a positive square at the origin: %q", document.ViewBox)
	}

	var rectCount int
	for _, element := range document.Elements {
		switch element.XMLName.Local {
		case "rect":
			rectCount++
			geometry.rectX = optionalLandingMarkNumber(t, "rect x", element.X, 0)
			geometry.rectY = optionalLandingMarkNumber(t, "rect y", element.Y, 0)
			geometry.rectWidth = parseLandingMarkNumber(t, "rect width", element.Width)
			geometry.rectHeight = parseLandingMarkNumber(t, "rect height", element.Height)
			geometry.cornerRadius = parseLandingMarkNumber(t, "rect rx", element.Rx)
			geometry.fill = parseLandingMarkColor(t, "rect fill", element.Fill)
		case "circle":
			if element.Fill != "none" || element.Stroke == "" {
				t.Fatalf("landing mark ring fill/stroke = %q/%q, want an outlined circle", element.Fill, element.Stroke)
			}
			opacity := optionalLandingMarkNumber(t, "circle stroke-opacity", element.StrokeOpacity, 1)
			if opacity < 0 || opacity > 1 {
				t.Fatalf("circle stroke-opacity = %v, want a value in [0,1]", opacity)
			}
			geometry.rings = append(geometry.rings, landingMarkRing{
				cx:            parseLandingMarkNumber(t, "circle cx", element.Cx),
				cy:            parseLandingMarkNumber(t, "circle cy", element.Cy),
				radius:        parseLandingMarkNumber(t, "circle radius", element.Radius),
				strokeWidth:   parseLandingMarkNumber(t, "circle stroke-width", element.StrokeWidth),
				strokeOpacity: opacity,
				stroke:        parseLandingMarkColor(t, "circle stroke", element.Stroke),
			})
		default:
			t.Fatalf("unexpected element %q in tracked landing mark", element.XMLName.Local)
		}
	}
	if rectCount != 1 || geometry.rectWidth <= 0 || geometry.rectHeight <= 0 || geometry.cornerRadius <= 0 ||
		geometry.cornerRadius*2 > geometry.rectWidth || geometry.cornerRadius*2 > geometry.rectHeight || len(geometry.rings) != 2 {
		t.Fatalf("landing mark topology = rects:%d geometry:%#v; want one rounded base and two rings", rectCount, geometry)
	}
	if geometry.rectX != 0 || geometry.rectY != 0 || geometry.rectWidth != geometry.viewBoxWidth || geometry.rectHeight != geometry.viewBoxHeight {
		t.Fatalf("landing mark base does not cover its viewBox: %#v", geometry)
	}
	first, second := geometry.rings[0], geometry.rings[1]
	if first.radius <= 0 || second.radius <= 0 || first.strokeWidth <= 0 || second.strokeWidth <= 0 ||
		first.cx >= second.cx || first.cy >= second.cy || first.strokeOpacity <= second.strokeOpacity {
		t.Fatalf("landing mark rings do not retain upper-left bright and lower-right muted spatial order: %#v", geometry.rings)
	}
	return geometry
}

func parseLandingMarkNumber(t *testing.T, name, value string) float64 {
	t.Helper()
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		t.Fatalf("parse finite %s %q: %v", name, value, err)
	}
	return number
}

func optionalLandingMarkNumber(t *testing.T, name, value string, fallback float64) float64 {
	t.Helper()
	if value == "" {
		return fallback
	}
	return parseLandingMarkNumber(t, name, value)
}

func parseLandingMarkColor(t *testing.T, name, value string) color.RGBA {
	t.Helper()
	if len(value) != 7 || value[0] != '#' {
		t.Fatalf("parse %s %q: want #RRGGBB", name, value)
	}
	component := func(start int) uint8 {
		number, err := strconv.ParseUint(value[start:start+2], 16, 8)
		if err != nil {
			t.Fatalf("parse %s %q: %v", name, value, err)
		}
		return uint8(number)
	}
	return color.RGBA{R: component(1), G: component(3), B: component(5), A: 255}
}

func assertMarkSpatialSignature(t *testing.T, screen *image.RGBA, geometry landingMarkGeometry, expectedOrigin image.Point, size, tolerance int) image.Point {
	// These headless assertions check selected SVG-derived features, not full
	// raster equivalence or rendering in a native host window.
	t.Helper()
	origin, found, reason := findLandingMarkSpatialSignature(screen, geometry, expectedOrigin, size, tolerance)
	if !found {
		t.Fatalf("SVG-derived mark probes did not match near %v at %dpx within %dpx: %s", expectedOrigin, size, tolerance, reason)
	}
	return origin
}

func findLandingMarkSpatialSignature(screen *image.RGBA, geometry landingMarkGeometry, expectedOrigin image.Point, size, tolerance int) (image.Point, bool, string) {
	if tolerance < 0 {
		return image.Point{}, false, "negative placement tolerance"
	}
	plan, err := makeLandingMarkProbePlan(geometry, size)
	if err != nil {
		return image.Point{}, false, err.Error()
	}
	lastFailure := "no candidate bounds were inside the screen"
	closestFailureDistance := 2*tolerance + 1
	for dy := -tolerance; dy <= tolerance; dy++ {
		for dx := -tolerance; dx <= tolerance; dx++ {
			origin := expectedOrigin.Add(image.Pt(dx, dy))
			bounds := image.Rect(origin.X, origin.Y, origin.X+size, origin.Y+size)
			if !bounds.In(screen.Bounds()) {
				continue
			}
			matched, reason := landingMarkMatchesAt(screen, geometry, plan, origin)
			if matched {
				return origin, true, ""
			}
			distance := absInt(dx) + absInt(dy)
			if distance < closestFailureDistance {
				closestFailureDistance = distance
				lastFailure = reason
			}
		}
	}
	return image.Point{}, false, lastFailure
}

func makeLandingMarkProbePlan(geometry landingMarkGeometry, size int) (landingMarkProbePlan, error) {
	if size <= 0 || geometry.viewBoxWidth <= 0 || geometry.viewBoxHeight <= 0 {
		return landingMarkProbePlan{}, fmt.Errorf("invalid mark size or viewBox")
	}
	scale := float64(size) / geometry.viewBoxWidth
	width := int(math.Round(geometry.rectWidth * scale))
	height := int(math.Round(geometry.rectHeight * scale))
	if width != size || height != size {
		return landingMarkProbePlan{}, fmt.Errorf("SVG base maps to %dx%d, not requested %dx%d bounds", width, height, size, size)
	}
	centerX := int(math.Floor((geometry.rectX + geometry.rectWidth/2) * scale))
	centerY := int(math.Floor((geometry.rectY + geometry.rectHeight/2) * scale))
	plan := landingMarkProbePlan{
		size:  size,
		scale: scale,
		edgePoints: []image.Point{
			image.Pt(centerX, 0), image.Pt(centerX, size-1),
			image.Pt(0, centerY), image.Pt(size-1, centerY),
		},
		surfacePoints: []image.Point{
			image.Pt(-2, -2), image.Pt(-3, -2), image.Pt(-2, -3),
			image.Pt(-3, -3), image.Pt(-1, -2), image.Pt(-2, -1),
		},
		featureOnlyRings: size == 26,
	}
	plan.cornerPoints = []image.Point{
		landingSVGPixel(geometry, scale, geometry.rectX+1, geometry.rectY+1),
		landingSVGPixel(geometry, scale, geometry.rectX+geometry.rectWidth-1, geometry.rectY+1),
		landingSVGPixel(geometry, scale, geometry.rectX+1, geometry.rectY+geometry.rectHeight-1),
		landingSVGPixel(geometry, scale, geometry.rectX+geometry.rectWidth-1, geometry.rectY+geometry.rectHeight-1),
	}
	plan.insideCorners = []image.Point{
		landingSVGPixel(geometry, scale, geometry.rectX+geometry.cornerRadius, geometry.rectY+geometry.cornerRadius),
		landingSVGPixel(geometry, scale, geometry.rectX+geometry.rectWidth-geometry.cornerRadius, geometry.rectY+geometry.cornerRadius),
		landingSVGPixel(geometry, scale, geometry.rectX+geometry.cornerRadius, geometry.rectY+geometry.rectHeight-geometry.cornerRadius),
		landingSVGPixel(geometry, scale, geometry.rectX+geometry.rectWidth-geometry.cornerRadius, geometry.rectY+geometry.rectHeight-geometry.cornerRadius),
	}
	var ok bool
	plan.basePoint, ok = nearestSafeBasePixel(geometry, size, scale)
	if !ok {
		return landingMarkProbePlan{}, fmt.Errorf("no anti-alias-safe base-center pixel at %dpx", size)
	}
	for index, ring := range geometry.rings {
		center := landingSVGPixel(geometry, scale, ring.cx, ring.cy)
		if !safeFillPixel(geometry, size, scale, center) {
			return landingMarkProbePlan{}, fmt.Errorf("ring %d center has no safe blue pixel at %dpx", index+1, size)
		}
		probes := landingMarkRingProbes{
			center:      center,
			strokeColor: compositeSVGStroke(geometry.fill, ring.stroke, ring.strokeOpacity),
		}
		if plan.featureOnlyRings {
			point, found := nearestRingFeaturePixel(geometry, size, scale, ring)
			if !found {
				return landingMarkProbePlan{}, fmt.Errorf("ring %d has no visible stroke witness at %dpx", index+1, size)
			}
			probes.strokePoints = []image.Point{point}
		} else {
			probes.strokePoints = safeRingStrokePixels(size, geometry, scale, ring)
			if len(probes.strokePoints) < 4 {
				return landingMarkProbePlan{}, fmt.Errorf("ring %d has only %d anti-alias-safe stroke pixels at %dpx; need four spatial samples", index+1, len(probes.strokePoints), size)
			}
		}
		plan.rings = append(plan.rings, probes)
	}
	for _, point := range append(append([]image.Point{}, plan.insideCorners...), plan.basePoint) {
		if !safeFillPixel(geometry, size, scale, point) {
			return landingMarkProbePlan{}, fmt.Errorf("interior fill probe %v is too close to an SVG anti-alias boundary at %dpx", point, size)
		}
	}
	return plan, nil
}

func landingSVGPixel(geometry landingMarkGeometry, scale, x, y float64) image.Point {
	return image.Pt(
		int(math.Floor((x-geometry.rectX)*scale)),
		int(math.Floor((y-geometry.rectY)*scale)),
	)
}

func nearestSafeBasePixel(geometry landingMarkGeometry, size int, scale float64) (image.Point, bool) {
	targetX := geometry.rectX + geometry.rectWidth/2
	targetY := geometry.rectY + geometry.rectHeight/2
	best := image.Point{}
	bestDistance := math.Inf(1)
	found := false
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			point := image.Pt(x, y)
			if !safeFillPixel(geometry, size, scale, point) {
				continue
			}
			sourceX, sourceY := landingPixelCenterSVG(geometry, scale, point)
			distance := math.Hypot(sourceX-targetX, sourceY-targetY)
			if distance <= 6 && distance < bestDistance {
				best, bestDistance, found = point, distance, true
			}
		}
	}
	return best, found
}

func safeFillPixel(geometry landingMarkGeometry, size int, scale float64, point image.Point) bool {
	if point.X < 0 || point.Y < 0 || point.X >= size || point.Y >= size {
		return false
	}
	sourceX, sourceY := landingPixelCenterSVG(geometry, scale, point)
	if !insideRoundedLandingRect(geometry, sourceX, sourceY) {
		return false
	}
	const antialiasClearancePixels = 0.55
	for _, ring := range geometry.rings {
		distance := math.Hypot(sourceX-ring.cx, sourceY-ring.cy)
		clearancePixels := (math.Abs(distance-ring.radius) - ring.strokeWidth/2) * scale
		if clearancePixels <= antialiasClearancePixels {
			return false
		}
	}
	return true
}

func insideRoundedLandingRect(geometry landingMarkGeometry, x, y float64) bool {
	if x < geometry.rectX || y < geometry.rectY || x >= geometry.rectX+geometry.rectWidth || y >= geometry.rectY+geometry.rectHeight {
		return false
	}
	closestX := min(max(x, geometry.rectX+geometry.cornerRadius), geometry.rectX+geometry.rectWidth-geometry.cornerRadius)
	closestY := min(max(y, geometry.rectY+geometry.cornerRadius), geometry.rectY+geometry.rectHeight-geometry.cornerRadius)
	return math.Hypot(x-closestX, y-closestY) <= geometry.cornerRadius
}

func landingPixelCenterSVG(geometry landingMarkGeometry, scale float64, point image.Point) (float64, float64) {
	return geometry.rectX + (float64(point.X)+0.5)/scale, geometry.rectY + (float64(point.Y)+0.5)/scale
}

func safeRingStrokePixels(size int, geometry landingMarkGeometry, scale float64, ring landingMarkRing) []image.Point {
	type candidate struct {
		point     image.Point
		clearance float64
	}
	const sectorCount = 8
	var sectors [sectorCount]candidate
	var hasSector [sectorCount]bool
	halfStrokePixels := ring.strokeWidth * scale / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			point := image.Pt(x, y)
			sourceX, sourceY := landingPixelCenterSVG(geometry, scale, point)
			dx, dy := sourceX-ring.cx, sourceY-ring.cy
			distancePixels := math.Abs(math.Hypot(dx, dy)-ring.radius) * scale
			clearance := halfStrokePixels - distancePixels
			if clearance < 0.55 {
				continue
			}
			angle := math.Atan2(dy, dx) + math.Pi
			sector := min(sectorCount-1, int(angle/(2*math.Pi)*sectorCount))
			if !hasSector[sector] || clearance > sectors[sector].clearance {
				sectors[sector] = candidate{point: point, clearance: clearance}
				hasSector[sector] = true
			}
		}
	}
	points := make([]image.Point, 0, sectorCount)
	for sector, found := range hasSector {
		if found {
			points = append(points, sectors[sector].point)
		}
	}
	return points
}

func nearestRingFeaturePixel(geometry landingMarkGeometry, size int, scale float64, ring landingMarkRing) (image.Point, bool) {
	best := image.Point{}
	bestClearance := math.Inf(-1)
	halfStrokePixels := ring.strokeWidth * scale / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			point := image.Pt(x, y)
			sourceX, sourceY := landingPixelCenterSVG(geometry, scale, point)
			distancePixels := math.Abs(math.Hypot(sourceX-ring.cx, sourceY-ring.cy)-ring.radius) * scale
			clearance := halfStrokePixels - distancePixels
			if clearance > bestClearance {
				best, bestClearance = point, clearance
			}
		}
	}
	return best, bestClearance >= -0.5
}
