package nativeui

import (
	"fmt"
	"image"
	"image/color"
	"math"
)

func landingMarkMatchesAt(screen *image.RGBA, geometry landingMarkGeometry, plan landingMarkProbePlan, origin image.Point) (bool, string) {
	toScreen := func(point image.Point) image.Point { return origin.Add(point) }
	firstSurface := toScreen(plan.surfacePoints[0])
	if !firstSurface.In(screen.Bounds()) {
		return false, "required surface sample at minX-2,minY-2 is outside the screen"
	}
	surfaceColor := screen.RGBAAt(firstSurface.X, firstSurface.Y)
	if colorDifference(surfaceColor, geometry.fill) <= 40 {
		return false, "outer surface sample is indistinguishable from the SVG base fill"
	}
	for _, point := range plan.surfacePoints {
		sample := toScreen(point)
		if !sample.In(screen.Bounds()) || insideMarkBounds(point, plan.size) {
			return false, fmt.Sprintf("outer surface probe %v is not a bounded point outside the mark", point)
		}
		if !colorsWithin(screen.RGBAAt(sample.X, sample.Y), surfaceColor, 12) {
			return false, fmt.Sprintf("outer surface is not uniform at probe %v", point)
		}
	}
	for _, point := range plan.edgePoints {
		if !screenHasColorNear(screen, toScreen(point), geometry.fill, 24, 0) {
			return false, fmt.Sprintf("source-derived outer edge at %v does not contain the base fill", point)
		}
	}
	for _, point := range plan.cornerPoints {
		corner := toScreen(point)
		if !corner.In(screen.Bounds()) {
			return false, fmt.Sprintf("source-derived rounded corner %v is outside the screen", point)
		}
		colorAtCorner := screen.RGBAAt(corner.X, corner.Y)
		if colorDifference(colorAtCorner, geometry.fill) <= 40 || !colorsWithin(colorAtCorner, surfaceColor, 12) {
			return false, fmt.Sprintf("rounded corner at %v must be non-blue and match the uniform exterior", point)
		}
	}
	for _, point := range plan.insideCorners {
		if !screenHasColorNear(screen, toScreen(point), geometry.fill, 24, 0) {
			return false, fmt.Sprintf("point just inside rounded corner at %v does not contain the source fill", point)
		}
	}
	if !screenHasColorNear(screen, toScreen(plan.basePoint), geometry.fill, 24, 0) {
		return false, fmt.Sprintf("safe base-center sample at %v does not contain the source fill", plan.basePoint)
	}
	for index, ring := range plan.rings {
		if !screenHasColorNear(screen, toScreen(ring.center), geometry.fill, 24, 0) {
			return false, fmt.Sprintf("ring %d center at %v is not an unfilled base pixel", index+1, ring.center)
		}
		for _, point := range ring.strokePoints {
			pixel := toScreen(point)
			actual := screen.RGBAAt(pixel.X, pixel.Y)
			if plan.featureOnlyRings {
				// At 26px, validate a visible source-derived witness for each ring.
				// The thin stroke does not support stable circular/color sampling.
				if colorDifference(actual, geometry.fill) < 40 {
					return false, fmt.Sprintf("26px ring %d has no visible stroke feature at %v", index+1, point)
				}
				continue
			}
			if !colorsWithin(actual, ring.strokeColor, 32) {
				return false, fmt.Sprintf("ring %d stroke at %v differs from SVG-composited color", index+1, point)
			}
		}
	}
	return true, ""
}

func insideMarkBounds(point image.Point, size int) bool {
	return point.X >= 0 && point.Y >= 0 && point.X < size && point.Y < size
}

func compositeSVGStroke(base, stroke color.RGBA, opacity float64) color.RGBA {
	blend := func(background, foreground uint8) uint8 {
		return uint8(math.Round(float64(background)*(1-opacity) + float64(foreground)*opacity))
	}
	return color.RGBA{
		R: blend(base.R, stroke.R),
		G: blend(base.G, stroke.G),
		B: blend(base.B, stroke.B),
		A: 255,
	}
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

func colorDifference(first, second color.RGBA) int {
	return max(absInt(int(first.R)-int(second.R)), absInt(int(first.G)-int(second.G)), absInt(int(first.B)-int(second.B)))
}
