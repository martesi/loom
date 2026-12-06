package nativeui

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"
)

func TestLandingMarkSpatialSignatureAdversarialProbes(t *testing.T) {
	geometry := loadLandingMarkGeometry(t)
	const size = 56
	const tolerance = 1
	background := color.RGBA{R: 35, G: 42, B: 55, A: 255}
	expectedOrigin := image.Pt(32, 32)

	tests := []syntheticMarkCase{
		{name: "valid rounded source probes", wantMatch: true},
		{name: "square mark blue corners", mutation: syntheticMarkMutation{squareMark: true}, wantReason: "rounded corner"},
		{name: "different non-blue corner surface", mutation: syntheticMarkMutation{differentCorner: 1}, wantReason: "rounded corner"},
		{name: "corrupt safe base-center pixel", mutation: syntheticMarkMutation{corruptBase: true}, wantReason: "base-center"},
		{name: "missing upper-left ring", mutation: syntheticMarkMutation{omitRing: 1}, wantReason: "ring 1 stroke"},
		{name: "missing lower-right ring", mutation: syntheticMarkMutation{omitRing: 2}, wantReason: "ring 2 stroke"},
		{name: "swapped ring strokes", mutation: syntheticMarkMutation{swapRings: true}, wantReason: "ring 1 stroke"},
		{name: "nearby blue patch", bluePatch: true, wantReason: "source-derived outer edge"},
		{name: "mark shifted beyond tolerance", shift: image.Pt(5, 0), wantReason: "source-derived outer edge"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan, err := makeLandingMarkProbePlan(geometry, size)
			if err != nil {
				t.Fatal(err)
			}
			screen := syntheticLandingMarkScene(t, geometry, plan, expectedOrigin, background, test)
			_, matched, reason := findLandingMarkSpatialSignature(screen, geometry, expectedOrigin, size, tolerance)
			if matched != test.wantMatch {
				t.Fatalf("spatial signature matched=%v, want %v (reason: %s)", matched, test.wantMatch, reason)
			}
			if test.wantReason != "" && !strings.Contains(reason, test.wantReason) {
				t.Fatalf("spatial signature failed for %q, want reason containing %q; got %q", test.name, test.wantReason, reason)
			}
		})
	}
}

type syntheticMarkMutation struct {
	squareMark      bool
	differentCorner int // One-based source-derived corner index; zero leaves all corners rounded.
	corruptBase     bool
	omitRing        int // One-based ring index; zero keeps both rings.
	swapRings       bool
}

type syntheticMarkCase struct {
	name       string
	mutation   syntheticMarkMutation
	shift      image.Point
	bluePatch  bool
	wantMatch  bool
	wantReason string
}

func syntheticLandingMarkScene(t *testing.T, geometry landingMarkGeometry, plan landingMarkProbePlan, origin image.Point, background color.RGBA, test syntheticMarkCase) *image.RGBA {
	t.Helper()
	screen := image.NewRGBA(image.Rect(0, 0, 128, 128))
	draw.Draw(screen, screen.Bounds(), &image.Uniform{C: background}, image.Point{}, draw.Src)
	paint := func(at image.Point, value color.RGBA) {
		point := origin.Add(test.shift).Add(at)
		if !point.In(screen.Bounds()) {
			t.Fatalf("synthetic probe %v is outside test screen", point)
		}
		screen.SetRGBA(point.X, point.Y, value)
	}
	if test.bluePatch {
		for y := 8; y < 16; y++ {
			for x := 8; x < 16; x++ {
				paint(image.Pt(x, y), geometry.fill)
			}
		}
		return screen
	}

	// This scene populates source-derived witness pixels only. It checks the
	// matcher against adversarial probe sets; it is not a second SVG renderer.
	for _, point := range plan.edgePoints {
		paint(point, geometry.fill)
	}
	for _, point := range plan.insideCorners {
		paint(point, geometry.fill)
	}
	paint(plan.basePoint, geometry.fill)
	for _, ring := range plan.rings {
		paint(ring.center, geometry.fill)
	}
	for index, point := range plan.cornerPoints {
		switch {
		case test.mutation.squareMark:
			paint(point, geometry.fill)
		case test.mutation.differentCorner == index+1:
			paint(point, color.RGBA{R: 190, G: 65, B: 78, A: 255})
		}
	}
	if test.mutation.corruptBase {
		paint(plan.basePoint, color.RGBA{R: 210, G: 38, B: 48, A: 255})
	}
	for ringIndex, ring := range plan.rings {
		for _, point := range ring.strokePoints {
			stroke := ring.strokeColor
			if test.mutation.omitRing == ringIndex+1 {
				stroke = geometry.fill
			} else if test.mutation.swapRings && len(plan.rings) == 2 {
				stroke = plan.rings[1-ringIndex].strokeColor
			}
			paint(point, stroke)
		}
	}
	return screen
}
