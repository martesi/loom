package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestReviewOracleMatchesPainterForBackwardCrossing(t *testing.T) {
	boxes := []chronolayout.Box{
		{ID: "a", X: 82, Y: 40, Width: 40, Height: 20},
		{ID: "d", X: 134, Y: 40, Width: 40, Height: 20},
		{ID: "b", X: 216, Y: -10, Width: 40, Height: 20},
		{ID: "c", X: 0, Y: 90, Width: 40, Height: 20},
	}
	edges := []chronolayout.Edge{
		{ID: "forward", Source: "a", Target: "d"},
		{ID: "backward", Source: "b", Target: "c"},
	}
	byID := make(map[string]chronolayout.Box, len(boxes))
	for _, box := range boxes {
		byID[box.ID] = box
	}
	// This is the same getBezierPath control-point golden asserted by the
	// chronolayout oracle test. Identity viewport values expose world points.
	want := map[string][4]canvasDrawnPoint{
		"forward":  {{X: 122, Y: 50}, {X: 128, Y: 50}, {X: 128, Y: 50}, {X: 134, Y: 50}},
		"backward": {{X: 256, Y: 0}, {X: 356, Y: 0}, {X: -100, Y: 100}, {X: 0, Y: 100}},
	}
	curves := make([]canvasDrawnCurve, 0, len(edges))
	for _, edge := range edges {
		curve := canvasDrawnCurveFor(
			edge.ID,
			displayedCanvasBox{layoutBox: byID[edge.Source]},
			displayedCanvasBox{layoutBox: byID[edge.Target]},
			service.Viewport{Zoom: 1},
			ui.Rect{},
		)
		if curve.Points != want[edge.ID] {
			t.Errorf("%s painter cubic = %#v, want getBezierPath golden %#v", edge.ID, curve.Points, want[edge.ID])
		}
		curves = append(curves, curve)
	}
	paintedCrossings := recordedNativeBezierCrossings(curves)
	if paintedCrossings != 1 {
		t.Fatalf("native painter cubic points contain %d crossings, want 1: %#v", paintedCrossings, curves)
	}
	oracleCrossings, err := chronolayout.RenderedBezierCrossings(boxes, edges, 0)
	if err != nil || oracleCrossings != paintedCrossings {
		t.Fatalf("chronolayout oracle found %d crossings (err %v), painter found %d", oracleCrossings, err, paintedCrossings)
	}
}
