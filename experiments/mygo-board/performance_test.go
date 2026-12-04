package main

import (
	"testing"
	"time"
)

func TestPanMetricsSeparateRequestedAndObservedDisplacement(t *testing.T) {
	started := time.Unix(10, 0)
	var metrics gestureMetrics
	metrics.begin(21, -14, started)
	metrics.frame(started.Add(2 * time.Millisecond))
	metrics.requested(20, -5)
	metrics.frame(started.Add(20 * time.Millisecond))
	metrics.requested(30, 5)
	metrics.frame(started.Add(60 * time.Millisecond))
	result := metrics.finish(71, -14, "software request", false, started.Add(65*time.Millisecond))
	if result.Frames != 3 || result.FrameGapP95MS != 40 || result.FrameGapMaxMS != 40 || result.FrameGapsOver34MS != 1 {
		t.Fatalf("frame metrics=%+v", result)
	}
	if result.RequestedDX != 50 || result.RequestedDY != 0 || result.ObservedCameraDX != 50 || result.ObservedCameraDY != 0 {
		t.Fatalf("displacement metrics=%+v", result)
	}
	if result.RendererAccelerated {
		t.Fatal("reported accelerated renderer when backend flag was false")
	}
	if result.RendererRequest != "software request" {
		t.Fatalf("renderer request=%q", result.RendererRequest)
	}
	if metrics.active {
		t.Fatal("finished gesture was not reset")
	}
}

func TestPanMetricsEmptyFrameWindowHasZeroGapStatistics(t *testing.T) {
	started := time.Unix(20, 0)
	var metrics gestureMetrics
	metrics.begin(0, 0, started)
	result := metrics.finish(0, 0, "hardware request", true, started.Add(time.Millisecond))
	if result.FrameGapP95MS != 0 || result.FrameGapMaxMS != 0 || result.FrameGapsOver34MS != 0 || !result.RendererAccelerated {
		t.Fatalf("empty frame metrics=%+v", result)
	}
}
