package main

import (
	"testing"
	"time"
)

func TestPanMetricsSeparateDisplacementAndIncludeGestureBoundaries(t *testing.T) {
	started := time.Unix(10, 0)
	var metrics gestureMetrics
	metrics.begin(21, -14, .75, started)
	metrics.drawCallback(started.Add(2 * time.Millisecond))
	metrics.requested(20, -5)
	metrics.drawCallback(started.Add(20 * time.Millisecond))
	metrics.requested(30, 5)
	metrics.drawCallback(started.Add(60 * time.Millisecond))
	result := metrics.finish(71, -14, .75, "software request", false, started.Add(65*time.Millisecond))
	if !result.Valid || result.DrawCallbacks != 3 || result.GapSamples != 4 {
		t.Fatalf("validity/sample metrics=%+v", result)
	}
	if result.CallbackGapP95MS == nil || *result.CallbackGapP95MS != 40 || result.CallbackGapMaxMS == nil || *result.CallbackGapMaxMS != 40 || result.CallbackGapsOver34MS != 1 {
		t.Fatalf("callback-gap metrics=%+v", result)
	}
	if result.StartToFirstDrawMS == nil || *result.StartToFirstDrawMS != 2 || result.LastDrawToGestureEndMS == nil || *result.LastDrawToGestureEndMS != 5 {
		t.Fatalf("boundary-gap metrics=%+v", result)
	}
	if result.RequestedDX != 50 || result.RequestedDY != 0 || result.StartCameraX != 21 || result.StartCameraY != -14 || result.ObservedCameraDX != 50 || result.ObservedCameraDY != 0 {
		t.Fatalf("displacement metrics=%+v", result)
	}
	if result.StartCameraBits != cameraBits(21, -14, .75) || result.EndCameraBits != cameraBits(71, -14, .75) {
		t.Fatalf("camera bit metrics=%+v", result)
	}
	if result.PainterAccelerated || result.RendererRequest != "software request" {
		t.Fatalf("renderer metrics=%+v", result)
	}
	if result.SampleSource != "mygo_painter_draw_callback_entry_not_presented_frames" {
		t.Fatalf("sample source=%q", result.SampleSource)
	}
	if metrics.active {
		t.Fatal("finished gesture was not reset")
	}
}

func TestPanMetricsMarksInsufficientDrawCallbacksInvalid(t *testing.T) {
	started := time.Unix(20, 0)
	tests := []struct {
		name  string
		draws []time.Duration
	}{
		{name: "no callbacks"},
		{name: "one callback", draws: []time.Duration{10 * time.Millisecond}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var metrics gestureMetrics
			metrics.begin(0, 0, .05, started)
			for _, at := range test.draws {
				metrics.drawCallback(started.Add(at))
			}
			result := metrics.finish(0, 0, .05, "hardware request", true, started.Add(100*time.Millisecond))
			if result.Valid || result.InvalidReason != "fewer_than_two_draw_callbacks" {
				t.Fatalf("insufficient callbacks marked valid: %+v", result)
			}
			if result.CallbackGapP95MS != nil || result.CallbackGapMaxMS != nil || result.GapSamples != 0 {
				t.Fatalf("invalid callback statistics must not look like zero-gap performance: %+v", result)
			}
		})
	}
}

func TestPanMetricsCountsStalledBoundaryAndInteriorGaps(t *testing.T) {
	started := time.Unix(30, 0)
	var metrics gestureMetrics
	metrics.begin(5, 6, .05, started)
	metrics.drawCallback(started.Add(40 * time.Millisecond)) // slow start boundary
	metrics.drawCallback(started.Add(55 * time.Millisecond))
	result := metrics.finish(5, 6, .05, "software request", false, started.Add(100*time.Millisecond)) // slow end boundary
	if !result.Valid || result.CallbackGapsOver34MS != 2 || result.CallbackGapMaxMS == nil || *result.CallbackGapMaxMS != 45 {
		t.Fatalf("stalled boundary gaps not represented: %+v", result)
	}
}

func TestCameraBitsPreserveSmallFloat32Drift(t *testing.T) {
	initial := cameraBits(36, 52, .05)
	drifted := cameraBits(float32(36.0001), 52, .05)
	if initial[0] == drifted[0] {
		t.Fatalf("camera bit representation hid small translation drift: initial=%v drifted=%v", initial, drifted)
	}
}
