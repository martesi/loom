package nativeui

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLandingMarkEmbeddingTracksWailsSVG(t *testing.T) {
	wailsMark, err := os.ReadFile(filepath.Join("..", "frontend", "public", "loom-mark.svg"))
	if err != nil {
		t.Fatalf("read Wails Loom mark: %v", err)
	}
	if !bytes.Equal(landingMarkSVG, wailsMark) {
		t.Fatal("embedded native Loom mark drifted from frontend/public/loom-mark.svg")
	}
	if unsupported := landingMark.Unsupported(); len(unsupported) != 0 {
		t.Fatalf("MyGo cannot render Wails Loom SVG features: %v", unsupported)
	}
}

func loadWailsMark(t *testing.T) *ui.SVG {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "frontend", "public", "loom-mark.svg"))
	if err != nil {
		t.Fatalf("read Wails Loom mark: %v", err)
	}
	mark, err := ui.ParseSVG(data)
	if err != nil {
		t.Fatalf("parse Wails Loom mark with MyGo: %v", err)
	}
	if unsupported := mark.Unsupported(); len(unsupported) != 0 {
		t.Fatalf("MyGo cannot render Wails Loom SVG features: %v", unsupported)
	}
	return mark
}

func assertMarkPixelsNear(t *testing.T, screen, expected *image.RGBA, x, y, toleranceX, toleranceY int) {
	t.Helper()
	wantBlue, wantWhite, wantMutedRing := markPixelCounts(expected)
	if wantBlue < 20 || wantWhite < 5 || wantMutedRing < 3 {
		t.Fatalf("source mark has too few diagnostic pixels: blue=%d white=%d muted-ring=%d", wantBlue, wantWhite, wantMutedRing)
	}
	for topY := y - toleranceY; topY <= y+toleranceY; topY++ {
		for topX := x - toleranceX; topX <= x+toleranceX; topX++ {
			bounds := image.Rect(topX, topY, topX+expected.Bounds().Dx(), topY+expected.Bounds().Dy())
			if !bounds.In(screen.Bounds()) {
				continue
			}
			gotBlue, gotWhite, gotMutedRing := markPixelCounts(screen.SubImage(bounds).(*image.RGBA))
			if gotBlue*4 >= wantBlue*3 && gotWhite*4 >= wantWhite*3 && gotMutedRing*4 >= wantMutedRing*3 {
				return
			}
		}
	}
	t.Fatalf("rendered mark pixels missing near (%d,%d), size=%dx%d; wanted at least 75%% of blue=%d, white=%d, and muted-ring=%d", x, y, expected.Bounds().Dx(), expected.Bounds().Dy(), wantBlue, wantWhite, wantMutedRing)
}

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

func loadLandingMarkGeometry(t *testing.T) landingMarkGeometry {
	t.Helper()
	var document svgMarkDocument
	if err := xml.Unmarshal(landingMarkSVG, &document); err != nil {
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
		t.Fatalf("landing mark viewBox geometry is not a positive square at the origin: %q", document.ViewBox)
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
	if rectCount != 1 || geometry.rectWidth <= 0 || geometry.rectHeight <= 0 || geometry.cornerRadius <= 0 || len(geometry.rings) != 2 {
		t.Fatalf("landing mark topology = rects:%d geometry:%#v; want one rounded base and two rings", rectCount, geometry)
	}
	if geometry.rectX != 0 || geometry.rectY != 0 || geometry.rectWidth != geometry.viewBoxWidth || geometry.rectHeight != geometry.viewBoxHeight {
		t.Fatalf("landing mark base does not cover its viewBox: %#v", geometry)
	}
	first, second := geometry.rings[0], geometry.rings[1]
	if first.radius <= 0 || second.radius <= 0 || first.strokeWidth <= 0 || second.strokeWidth <= 0 ||
		first.cx >= second.cx || first.cy >= second.cy || first.strokeOpacity <= second.strokeOpacity {
		t.Fatalf("landing mark rings do not retain upper-left and lower-right spatial order: %#v", geometry.rings)
	}
	return geometry
}

func parseLandingMarkNumber(t *testing.T, name, value string) float64 {
	t.Helper()
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		t.Fatalf("parse %s %q: %v", name, value, err)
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

func assertMarkSpatialSignature(t *testing.T, screen, expected *image.RGBA, geometry landingMarkGeometry, expectedOrigin image.Point, toleranceX, toleranceY int) image.Point {
	t.Helper()
	origin, found, reason := findLandingMarkSpatialSignature(screen, expected, geometry, expectedOrigin, toleranceX, toleranceY)
	if !found {
		t.Fatalf("rendered mark at size %dx%d has no source-derived spatial signature near %v within (%d,%d) pixels: %s", expected.Bounds().Dx(), expected.Bounds().Dy(), expectedOrigin, toleranceX, toleranceY, reason)
	}
	return origin
}

func findLandingMarkSpatialSignature(screen, expected *image.RGBA, geometry landingMarkGeometry, expectedOrigin image.Point, toleranceX, toleranceY int) (image.Point, bool, string) {
	scale := float64(expected.Bounds().Dx()) / geometry.viewBoxWidth
	baseCenterX, baseCenterY := geometry.rectX+geometry.rectWidth/2, geometry.rectY+geometry.rectHeight/2
	for _, ring := range geometry.rings {
		if math.Hypot(baseCenterX-ring.cx, baseCenterY-ring.cy) <= ring.radius+ring.strokeWidth/2 {
			return image.Point{}, false, fmt.Sprintf("base-center diagnostic overlaps ring %#v", ring)
		}
	}
	cornerOffset := math.Min(1, geometry.cornerRadius*0.25)
	baseColor := geometry.fill
	bestOrigin := image.Point{}
	bestScore := -1
	lastFailure := "no candidate origin was within the screen"
	farthestStage := 0
	noteFailure := func(stage int, reason string) {
		if stage >= farthestStage {
			farthestStage = stage
			lastFailure = reason
		}
	}
	sourcePixel := func(origin image.Point, x, y float64) image.Point {
		return image.Pt(origin.X+int(math.Floor(x*scale)), origin.Y+int(math.Floor(y*scale)))
	}
	for yOffset := -toleranceY; yOffset <= toleranceY; yOffset++ {
		for xOffset := -toleranceX; xOffset <= toleranceX; xOffset++ {
			origin := image.Pt(expectedOrigin.X+xOffset, expectedOrigin.Y+yOffset)
			markBounds := image.Rect(origin.X, origin.Y, origin.X+expected.Bounds().Dx(), origin.Y+expected.Bounds().Dy())
			if !markBounds.In(screen.Bounds()) {
				continue
			}
			markPoint := func(x, y float64) image.Point {
				return image.Pt(origin.X+int(math.Round(x*scale)), origin.Y+int(math.Round(y*scale)))
			}

			// Anchor the candidate to all four source-derived outer edges before
			// checking corners. A shifted candidate inside a square mark must not
			// reinterpret blue interior pixels as the rounded outer corner.
			top := sourcePixel(origin, baseCenterX, geometry.rectY)
			bottom := sourcePixel(origin, baseCenterX, geometry.rectY+geometry.rectHeight-1)
			left := sourcePixel(origin, geometry.rectX, baseCenterY)
			right := sourcePixel(origin, geometry.rectX+geometry.rectWidth-1, baseCenterY)
			anchored := true
			for _, edge := range []image.Point{top, bottom, left, right} {
				if !edge.In(screen.Bounds()) || !screenHasColorNear(screen, edge, baseColor, 24, 0) {
					anchored = false
					break
				}
			}
			if !anchored {
				noteFailure(1, fmt.Sprintf("candidate origin %v does not match the four source-derived outer edges", origin))
				continue
			}
			exterior := []image.Point{
				{X: top.X, Y: top.Y - 1},
				{X: bottom.X, Y: bottom.Y + 1},
				{X: left.X - 1, Y: left.Y},
				{X: right.X + 1, Y: right.Y},
			}
			for _, point := range exterior {
				if !point.In(screen.Bounds()) || colorDifference(screen.RGBAAt(point.X, point.Y), baseColor) <= 24 {
					anchored = false
					break
				}
			}
			if !anchored {
				noteFailure(2, fmt.Sprintf("candidate origin %v does not separate the mark edges from the exterior surface", origin))
				continue
			}

			// The outer rounded corner must match its adjacent exterior surface,
			// and remain distinct from the source blue fill.
			corner := markPoint(geometry.rectX+cornerOffset, geometry.rectY+cornerOffset)
			exteriorCorner := image.Pt(corner.X-1, corner.Y-1)
			if !corner.In(screen.Bounds()) || !exteriorCorner.In(screen.Bounds()) ||
				colorDifference(screen.RGBAAt(corner.X, corner.Y), baseColor) <= 24 ||
				!colorsWithin(screen.RGBAAt(corner.X, corner.Y), screen.RGBAAt(exteriorCorner.X, exteriorCorner.Y), 8) {
				noteFailure(3, fmt.Sprintf("rounded corner at %v must be non-blue and match exterior %v", corner, exteriorCorner))
				continue
			}
			insideNearCorner := []image.Point{
				markPoint(geometry.rectX+geometry.cornerRadius+2, geometry.rectY+1),
				markPoint(geometry.rectX+1, geometry.rectY+geometry.cornerRadius+2),
			}
			interiorMatches := true
			for _, point := range insideNearCorner {
				if !screenHasColorNear(screen, point, baseColor, 24, 0) {
					interiorMatches = false
					break
				}
			}
			if !interiorMatches {
				noteFailure(4, fmt.Sprintf("points just inside rounded corner near %v do not match the source fill", corner))
				continue
			}
			base := markPoint(baseCenterX, baseCenterY)
			if !screenHasColorNear(screen, base, baseColor, 24, 0) {
				noteFailure(5, fmt.Sprintf("base center at %v differs from source", base))
				continue
			}
			matchedSamples := 0
			totalSamples := 0
			spatialMatch := true
			for _, ring := range geometry.rings {
				center := markPoint(ring.cx, ring.cy)
				if !screenHasColorNear(screen, center, baseColor, 24, 0) {
					spatialMatch = false
					noteFailure(6, fmt.Sprintf("ring center at %v is not unfilled at origin %v: source-base=%#v screen=%#v", center, origin, baseColor, screen.RGBAAt(center.X, center.Y)))
					break
				}
				ringMatches, ringSamples := matchLandingMarkRing(screen, origin, ring, scale, baseColor)
				minimumRingMatches := max(2, int(math.Round(4*scale)))
				if ringSamples == 0 || ringMatches < minimumRingMatches {
					spatialMatch = false
					noteFailure(7, fmt.Sprintf("ring at SVG (%.1f,%.1f) matched %d/%d source stroke pixels", ring.cx, ring.cy, ringMatches, ringSamples))
					break
				}
				matchedSamples += ringMatches
				totalSamples += ringSamples
			}
			if spatialMatch && matchedSamples > bestScore && totalSamples > 0 {
				bestScore = matchedSamples
				bestOrigin = origin
			}
		}
	}
	if bestScore >= 0 {
		return bestOrigin, true, ""
	}
	return image.Point{}, false, lastFailure
}

func TestLandingMarkSpatialSignatureRejectsSquareCorner(t *testing.T) {
	mark := loadWailsMark(t)
	expected := mark.Image(56, 56, nil)
	geometry := loadLandingMarkGeometry(t)
	background := color.RGBA{R: 35, G: 42, B: 55, A: 255}
	screen := image.NewRGBA(image.Rect(0, 0, 80, 80))
	draw.Draw(screen, screen.Bounds(), &image.Uniform{C: background}, image.Point{}, draw.Src)
	origin := image.Pt(12, 12)
	markBounds := image.Rectangle{Min: origin, Max: origin.Add(image.Pt(56, 56))}
	draw.Draw(screen, markBounds, &image.Uniform{C: geometry.fill}, image.Point{}, draw.Src)
	draw.Draw(screen, markBounds, expected, expected.Bounds().Min, draw.Over)

	if _, found, reason := findLandingMarkSpatialSignature(screen, expected, geometry, origin, 3, 3); found {
		t.Fatalf("square-corner mark passed rounded silhouette signature at %v", origin)
	} else if !strings.Contains(reason, "rounded corner") {
		t.Fatalf("square-corner mark was rejected for an unexpected reason: %s", reason)
	}
}

func matchLandingMarkRing(screen *image.RGBA, origin image.Point, ring landingMarkRing, scale float64, base color.RGBA) (matched, total int) {
	center := image.Pt(origin.X+int(math.Round(ring.cx*scale)), origin.Y+int(math.Round(ring.cy*scale)))
	radius := ring.radius * scale
	halfStroke := ring.strokeWidth * scale / 2
	outerRadius := radius + halfStroke + 1
	innerRadius := max(float64(0), radius-halfStroke-1)
	strokeColor := blendLandingMarkStroke(base, ring.stroke, ring.strokeOpacity)
	for y := max(center.Y-int(math.Ceil(outerRadius)), 0); y <= min(center.Y+int(math.Ceil(outerRadius)), screen.Bounds().Max.Y-1); y++ {
		for x := max(center.X-int(math.Ceil(outerRadius)), 0); x <= min(center.X+int(math.Ceil(outerRadius)), screen.Bounds().Max.X-1); x++ {
			distance := math.Hypot(float64(x-center.X), float64(y-center.Y))
			if distance < innerRadius || distance > outerRadius {
				continue
			}
			total++
			if colorDifference(screen.RGBAAt(x, y), strokeColor) <= 80 {
				matched++
			}
		}
	}
	return matched, total
}

func blendLandingMarkStroke(background, foreground color.RGBA, opacity float64) color.RGBA {
	blend := func(back, front uint8) uint8 {
		return uint8(math.Round(float64(back)*(1-opacity) + float64(front)*opacity))
	}
	return color.RGBA{
		R: blend(background.R, foreground.R),
		G: blend(background.G, foreground.G),
		B: blend(background.B, foreground.B),
		A: 255,
	}
}

func colorDifference(first, second color.RGBA) int {
	return max(absInt(int(first.R)-int(second.R)), absInt(int(first.G)-int(second.G)), absInt(int(first.B)-int(second.B)))
}

func screenHasColorNear(screen *image.RGBA, point image.Point, expected color.RGBA, tolerance, radius int) bool {
	for y := point.Y - radius; y <= point.Y+radius; y++ {
		for x := point.X - radius; x <= point.X+radius; x++ {
			if image.Pt(x, y).In(screen.Bounds()) && colorsWithin(screen.RGBAAt(x, y), expected, tolerance) {
				return true
			}
		}
	}
	return false
}

func colorsWithin(actual, expected color.RGBA, tolerance int) bool {
	return absInt(int(actual.R)-int(expected.R)) <= tolerance &&
		absInt(int(actual.G)-int(expected.G)) <= tolerance &&
		absInt(int(actual.B)-int(expected.B)) <= tolerance &&
		absInt(int(actual.A)-int(expected.A)) <= tolerance
}

func landingRecentMarkOrigin(nameRect ui.Rect, viewportWidth int) image.Point {
	rowGap, rowY := 14, pixelRound(nameRect.Y)-1
	if viewportWidth < 560 {
		rowGap, rowY = 12, pixelRound(nameRect.Y)+10
	}
	return image.Pt(pixelRound(nameRect.X)-landingRepoMarkSize-rowGap, rowY)
}

func markPixelCounts(img *image.RGBA) (blue, white, mutedRing int) {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R <= 8 && pixel.G >= 95 && pixel.G <= 110 && pixel.B >= 185 && pixel.B <= 210 {
				blue++
			}
			if pixel.R >= 245 && pixel.G >= 245 && pixel.B >= 245 {
				white++
			}
			if pixel.R >= 115 && pixel.R <= 165 && pixel.G >= 165 && pixel.G <= 205 && pixel.B >= 210 && pixel.B <= 245 {
				mutedRing++
			}
		}
	}
	return blue, white, mutedRing
}

func assertLandingMarkIsDecorative(t *testing.T, tester *ui.Tester) {
	t.Helper()
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleImage {
			t.Fatalf("decorative Loom mark unexpectedly appears in accessibility tree: %#v", node)
		}
	}
}

func assertLandingButtonFocusable(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, label)
	if !found || !button.Focusable || button.Bounds.W <= 0 || button.Bounds.H <= 0 {
		t.Fatalf("landing button %q accessibility target = %#v, found=%v", label, button, found)
	}
}

func landingMarkViewports() []struct {
	name          string
	width, height int
} {
	return []struct {
		name          string
		width, height int
	}{
		{name: "normal", width: 1200, height: 800},
		{name: "narrow", width: 360, height: 640},
	}
}

func themeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

func pixelRound(value float32) int { return int(value + 0.5) }
