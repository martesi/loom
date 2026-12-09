package nativeui

import (
	"slices"
	"sync"
)

type canvasCurveRecorder struct {
	mu     sync.Mutex
	curves []canvasDrawnCurve
}

func (r *canvasCurveRecorder) record(curves []canvasDrawnCurve) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.curves = append(r.curves[:0], curves...)
}

func (r *canvasCurveRecorder) snapshot() []canvasDrawnCurve {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.curves)
}
