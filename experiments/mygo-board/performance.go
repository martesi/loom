package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"
)

const slowFrameThreshold = 34 * time.Millisecond

type gestureMetrics struct {
	active       bool
	started      time.Time
	lastFrame    time.Time
	frameGaps    []float64
	frameCount   int
	slowFrames   int
	requestedX   float64
	requestedY   float64
	startCameraX float32
	startCameraY float32
}

type panMeasurement struct {
	Frames              int     `json:"frames"`
	FrameGapP95MS       float64 `json:"frame_gap_p95_ms"`
	FrameGapMaxMS       float64 `json:"frame_gap_max_ms"`
	FrameGapsOver34MS   int     `json:"frame_gaps_over_34ms"`
	RequestedDX         float64 `json:"requested_dx_px"`
	RequestedDY         float64 `json:"requested_dy_px"`
	ObservedCameraDX    float64 `json:"observed_camera_dx_px"`
	ObservedCameraDY    float64 `json:"observed_camera_dy_px"`
	DurationMS          float64 `json:"duration_ms"`
	RendererRequest     string  `json:"renderer_request"`
	RendererAccelerated bool    `json:"painter_accelerated"`
}

func (g *gestureMetrics) begin(cameraX, cameraY float32, now time.Time) {
	*g = gestureMetrics{
		active:       true,
		started:      now,
		startCameraX: cameraX,
		startCameraY: cameraY,
	}
}

func (g *gestureMetrics) requested(dx, dy float32) {
	if !g.active {
		return
	}
	g.requestedX += float64(dx)
	g.requestedY += float64(dy)
}

func (g *gestureMetrics) frame(now time.Time) {
	if !g.active {
		return
	}
	g.frameCount++
	if !g.lastFrame.IsZero() {
		gap := now.Sub(g.lastFrame)
		g.frameGaps = append(g.frameGaps, float64(gap)/float64(time.Millisecond))
		if gap > slowFrameThreshold {
			g.slowFrames++
		}
	}
	g.lastFrame = now
}

func (g *gestureMetrics) finish(cameraX, cameraY float32, rendererRequest string, accelerated bool, now time.Time) panMeasurement {
	gaps := slices.Clone(g.frameGaps)
	slices.Sort(gaps)
	var p95, maximum float64
	if len(gaps) > 0 {
		p95 = gaps[int(math.Ceil(float64(len(gaps))*0.95))-1]
		maximum = gaps[len(gaps)-1]
	}
	measurement := panMeasurement{
		Frames:              g.frameCount,
		FrameGapP95MS:       p95,
		FrameGapMaxMS:       maximum,
		FrameGapsOver34MS:   g.slowFrames,
		RequestedDX:         g.requestedX,
		RequestedDY:         g.requestedY,
		ObservedCameraDX:    float64(cameraX - g.startCameraX),
		ObservedCameraDY:    float64(cameraY - g.startCameraY),
		DurationMS:          float64(now.Sub(g.started)) / float64(time.Millisecond),
		RendererRequest:     rendererRequest,
		RendererAccelerated: accelerated,
	}
	*g = gestureMetrics{}
	return measurement
}

func reportPanMeasurement(measurement panMeasurement) {
	data, err := json.Marshal(measurement)
	if err != nil {
		fmt.Printf("MYGO_PAN_METRICS_ERROR %v\n", err)
		return
	}
	fmt.Printf("MYGO_PAN_METRICS %s\n", data)
}
