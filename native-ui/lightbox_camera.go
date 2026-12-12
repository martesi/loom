package nativeui

import (
	"math"

	"github.com/egoist/mygo/ui"
)

const (
	lightboxZoomMultiplier = 2
	lightboxWheelFactor    = 100
	lightboxKeyboardPan    = 50
)

type lightboxCamera struct {
	zoom     float64
	viewport ui.Rect
	sourceW  int
	sourceH  int
	offsetX  float64 // Unscaled offsets, as in Wails' Zoom plugin.
	offsetY  float64
	pointerX float64
	pointerY float64
	dragging bool
}

func (camera lightboxCamera) fit() (float64, float64) {
	w, h := float64(camera.sourceW), float64(camera.sourceH)
	if w <= 0 || h <= 0 || camera.viewport.W <= 0 || camera.viewport.H <= 0 {
		return 0, 0
	}
	scale := min(1, float64(camera.viewport.W)/w, float64(camera.viewport.H)/h)
	return max(1, math.Round(w*scale)), max(1, math.Round(h*scale))
}

func lightboxRoundZoom(value float64) float64 { return math.Round(value*1e5) / 1e5 }

func (camera lightboxCamera) maxZoom() float64 {
	w, _ := camera.fit()
	if w == 0 {
		return 1
	}
	// Wails configures maxZoomPixelRatio=2 and uses natural image dimensions.
	return max(1, lightboxRoundZoom(2*float64(camera.sourceW)/w))
}

func (camera *lightboxCamera) pan(dx, dy float64) {
	w, h := camera.fit()
	limitX := max(0, (w-float64(camera.viewport.W)/camera.zoom)/2)
	limitY := max(0, (h-float64(camera.viewport.H)/camera.zoom)/2)
	camera.offsetX = min(limitX, max(-limitX, camera.offsetX+dx))
	camera.offsetY = min(limitY, max(-limitY, camera.offsetY+dy))
}

func (camera *lightboxCamera) changeZoom(target, x, y float64) {
	if math.IsNaN(target) || math.IsInf(target, 0) {
		return
	}
	maximum := camera.maxZoom()
	switch {
	case target+0.01 >= maximum:
		target = maximum
	case target-0.01 <= 1:
		target = 1
	}
	next := lightboxRoundZoom(target)
	delta := 1/next - 1/camera.zoom
	camera.zoom = next
	camera.pan(x*delta, y*delta)
}

func (camera *lightboxCamera) imageBounds(stage ui.Rect) ui.Rect {
	if camera.viewport.W != stage.W || camera.viewport.H != stage.H {
		camera.viewport = stage
		camera.changeZoom(camera.zoom, 0, 0)
	}
	w, h := camera.fit()
	width, height := float32(w*camera.zoom), float32(h*camera.zoom)
	return ui.Rect{
		X: stage.X + (stage.W-width)/2 + float32(camera.offsetX*camera.zoom),
		Y: stage.Y + (stage.H-height)/2 + float32(camera.offsetY*camera.zoom),
		W: width, H: height,
	}
}

func (camera *lightboxCamera) input(event surfaceInput) bool {
	x, y := float64(event.X), float64(event.Y)
	anchorX, anchorY := x-float64(camera.viewport.W)/2, y-float64(camera.viewport.H)/2
	// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
	switch event.Kind {
	case inputScroll:
		if math.Abs(float64(event.DY)) > math.Abs(float64(event.DX)) {
			delta := -float64(event.DY)
			factor := math.Pow(min(1+math.Abs(delta/lightboxWheelFactor), 2), math.Copysign(1, delta))
			camera.changeZoom(camera.zoom*factor, anchorX, anchorY)
			return true
		}
		return camera.zoom > 1
	case inputZoom:
		if event.Scale > 0 {
			camera.changeZoom(camera.zoom*float64(event.Scale), anchorX, anchorY)
			return true
		}
	case ui.InputPointerDown:
		if event.Button != 0 {
			return false
		}
		if event.Clicks == 2 {
			target := 1.0
			if camera.zoom != camera.maxZoom() {
				target = camera.zoom * max(math.Sqrt(camera.maxZoom()), lightboxZoomMultiplier)
			}
			camera.changeZoom(target, anchorX, anchorY)
			return true
		}
		if camera.zoom > 1 {
			camera.dragging = true
			camera.pointerX, camera.pointerY = x, y
			return true
		}
	case inputPointerMove:
		if camera.dragging {
			camera.pan((x-camera.pointerX)/camera.zoom, (y-camera.pointerY)/camera.zoom)
			camera.pointerX, camera.pointerY = x, y
			return true
		}
	case ui.InputPointerUp:
		if camera.dragging && event.Button == 0 {
			camera.dragging = false
			return true
		}
	}
	return false
}
