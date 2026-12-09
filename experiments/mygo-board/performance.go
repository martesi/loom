package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"
)

const slowCallbackGapThreshold = 34 * time.Millisecond

type gestureMetrics struct {
	active       bool
	started      time.Time
	firstDraw    time.Time
	lastDraw     time.Time
	drawGaps     []float64
	drawCount    int
	requestedX   float64
	requestedY   float64
	startCameraX float32
	startCameraY float32
	startCameraZ float32
}

type panMeasurement struct {
	Valid                  bool      `json:"valid"`
	InvalidReason          string    `json:"invalid_reason,omitempty"`
	SampleSource           string    `json:"sample_source"`
	DrawCallbacks          int       `json:"draw_callbacks"`
	GapSamples             int       `json:"callback_gap_samples"`
	CallbackGapP95MS       *float64  `json:"callback_gap_p95_ms"`
	CallbackGapMaxMS       *float64  `json:"callback_gap_max_ms"`
	CallbackGapsOver34MS   int       `json:"callback_gaps_over_34ms"`
	StartToFirstDrawMS     *float64  `json:"gesture_start_to_first_draw_ms"`
	LastDrawToGestureEndMS *float64  `json:"last_draw_to_gesture_end_ms"`
	RequestedDX            float64   `json:"requested_dx_px"`
	RequestedDY            float64   `json:"requested_dy_px"`
	StartCameraX           float64   `json:"start_camera_x"`
	StartCameraY           float64   `json:"start_camera_y"`
	StartCameraBits        [3]string `json:"start_camera_bits"`
	EndCameraBits          [3]string `json:"end_camera_bits"`
	ObservedCameraDX       float64   `json:"observed_camera_dx_px"`
	ObservedCameraDY       float64   `json:"observed_camera_dy_px"`
	DurationMS             float64   `json:"duration_ms"`
	RendererRequest        string    `json:"renderer_request"`
	PainterAccelerated     bool      `json:"painter_accelerated"`
}

func (g *gestureMetrics) begin(cameraX, cameraY, cameraZoom float32, now time.Time) {
	*g = gestureMetrics{
		active:       true,
		started:      now,
		startCameraX: cameraX,
		startCameraY: cameraY,
		startCameraZ: cameraZoom,
	}
}

func (g *gestureMetrics) requested(dx, dy float32) {
	if !g.active {
		return
	}
	g.requestedX += float64(dx)
	g.requestedY += float64(dy)
}

// drawCallback records entry to MyGo's painter draw callback, not presentation.
func (g *gestureMetrics) drawCallback(now time.Time) {
	if !g.active {
		return
	}
	g.drawCount++
	if g.firstDraw.IsZero() {
		g.firstDraw = now
	}
	if !g.lastDraw.IsZero() {
		g.drawGaps = append(g.drawGaps, float64(now.Sub(g.lastDraw))/float64(time.Millisecond))
	}
	g.lastDraw = now
}

func (g *gestureMetrics) finish(cameraX, cameraY, cameraZoom float32, rendererRequest string, accelerated bool, now time.Time) panMeasurement {
	measurement := panMeasurement{
		Valid:              g.drawCount >= 2,
		SampleSource:       "mygo_painter_draw_callback_entry_not_presented_frames",
		DrawCallbacks:      g.drawCount,
		RequestedDX:        g.requestedX,
		RequestedDY:        g.requestedY,
		StartCameraX:       float64(g.startCameraX),
		StartCameraY:       float64(g.startCameraY),
		StartCameraBits:    cameraBits(g.startCameraX, g.startCameraY, g.startCameraZ),
		EndCameraBits:      cameraBits(cameraX, cameraY, cameraZoom),
		ObservedCameraDX:   float64(cameraX - g.startCameraX),
		ObservedCameraDY:   float64(cameraY - g.startCameraY),
		DurationMS:         float64(now.Sub(g.started)) / float64(time.Millisecond),
		RendererRequest:    rendererRequest,
		PainterAccelerated: accelerated,
	}
	if g.drawCount < 2 {
		measurement.InvalidReason = "fewer_than_two_draw_callbacks"
	} else {
		startGap := float64(g.firstDraw.Sub(g.started)) / float64(time.Millisecond)
		endGap := float64(now.Sub(g.lastDraw)) / float64(time.Millisecond)
		measurement.StartToFirstDrawMS = floatPointer(startGap)
		measurement.LastDrawToGestureEndMS = floatPointer(endGap)
		gaps := make([]float64, 0, len(g.drawGaps)+2)
		gaps = append(gaps, startGap)
		gaps = append(gaps, g.drawGaps...)
		gaps = append(gaps, endGap)
		slices.Sort(gaps)
		measurement.GapSamples = len(gaps)
		p95 := gaps[int(math.Ceil(float64(len(gaps))*0.95))-1]
		maximum := gaps[len(gaps)-1]
		measurement.CallbackGapP95MS = floatPointer(p95)
		measurement.CallbackGapMaxMS = floatPointer(maximum)
		for _, gap := range gaps {
			if gap > float64(slowCallbackGapThreshold)/float64(time.Millisecond) {
				measurement.CallbackGapsOver34MS++
			}
		}
	}
	*g = gestureMetrics{}
	return measurement
}

func floatPointer(value float64) *float64 { return &value }

func cameraBits(x, y, zoom float32) [3]string {
	return [3]string{
		fmt.Sprintf("%08x", math.Float32bits(x)),
		fmt.Sprintf("%08x", math.Float32bits(y)),
		fmt.Sprintf("%08x", math.Float32bits(zoom)),
	}
}

func reportPanMeasurement(measurement panMeasurement) {
	data, err := json.Marshal(measurement)
	if err != nil {
		fmt.Printf("MYGO_PAN_METRICS_ERROR %v\n", err)
		return
	}
	fmt.Printf("MYGO_PAN_METRICS %s\n", data)
}
