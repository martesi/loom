package nativeui

import (
	"math"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func zoomViewport(viewport service.Viewport, factor float64) service.Viewport {
	viewport.Zoom = max(canvasMinimumZoom, min(4.0, viewport.Zoom*factor))
	return viewport
}

func resetCameraViewport(viewport service.Viewport, bounds ui.Rect) (service.Viewport, bool) {
	if !validViewport(viewport) || !finiteResetCameraBound(bounds.X) || !finiteResetCameraBound(bounds.Y) ||
		!finiteResetCameraBound(bounds.W) || !finiteResetCameraBound(bounds.H) || bounds.W <= 0 || bounds.H <= 0 {
		return service.Viewport{}, false
	}
	centerX, centerY := float64(bounds.W)/2, float64(bounds.H)/2
	reset := service.Viewport{
		X:    centerX - (centerX-viewport.X)/viewport.Zoom,
		Y:    centerY - (centerY-viewport.Y)/viewport.Zoom,
		Zoom: 1,
	}
	return reset, validViewport(reset)
}

func finiteResetCameraBound(value float32) bool {
	return !math.IsNaN(float64(value)) && !math.IsInf(float64(value), 0)
}
