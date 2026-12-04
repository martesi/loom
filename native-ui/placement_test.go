package nativeui

import (
	"testing"

	"loom/internal/service"
)

func TestNextCanvasPositionFindsUnoccupiedVisibleCells(t *testing.T) {
	canvas := &service.CanvasData{Images: []service.ImageInfo{
		{ID: 1, Placed: true, CanvasX: 24, CanvasY: 24},
		{ID: 2, Placed: true, CanvasX: 268, CanvasY: 24},
		{ID: 3, Placed: true, CanvasX: 512, CanvasY: 24},
		{ID: 4, Placed: true, CanvasX: 24, CanvasY: 144},
		{ID: 5, Placed: false, CanvasX: 24, CanvasY: 24},
	}}
	x, y, err := nextCanvasPosition(canvas, service.Viewport{Zoom: 1}, 760, 500)
	if err != nil {
		t.Fatal(err)
	}
	if x != 268 || y != 144 {
		t.Fatalf("nextCanvasPosition() = (%v, %v), want first free cell (268, 144)", x, y)
	}
}

func TestNextCanvasPositionRespectsCameraAndReportsFullViewport(t *testing.T) {
	x, y, err := nextCanvasPosition(&service.CanvasData{}, service.Viewport{X: -100, Y: -50, Zoom: 2}, 500, 300)
	if err != nil {
		t.Fatal(err)
	}
	if x != 62 || y != 37 {
		t.Fatalf("camera-relative position = (%v, %v), want (62, 37)", x, y)
	}
	if _, _, err := nextCanvasPosition(&service.CanvasData{}, service.Viewport{Zoom: 1}, 220, 100); err == nil {
		t.Fatal("placement succeeded in a viewport with no complete card cell")
	}
}

func TestNextCanvasPositionUsesConstrainedCanvasBoundsAfterPanAndZoom(t *testing.T) {
	// Bounds represent the Canvas content box, not the full application window.
	// At 1.5× zoom this box has one complete card cell.
	canvas := &service.CanvasData{Images: []service.ImageInfo{
		{ID: 1, Placed: true, CanvasX: 20, CanvasY: 2},
	}}
	if _, _, err := nextCanvasPosition(canvas, service.Viewport{X: 30, Y: -15, Zoom: 1.5}, 350, 170); err == nil {
		t.Fatal("placement overlapped the only visible cell in constrained bounds")
	}
	x, y, err := nextCanvasPosition(&service.CanvasData{}, service.Viewport{X: 30, Y: -15, Zoom: 1.5}, 350, 170)
	if err != nil {
		t.Fatal(err)
	}
	if x != -4 || y != 26 {
		t.Fatalf("position for constrained, panned canvas = (%v, %v), want (-4, 26)", x, y)
	}
}
