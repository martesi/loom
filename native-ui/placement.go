package nativeui

import (
	"fmt"

	"loom/internal/service"
)

const (
	canvasCardWidth  = 220.0
	canvasCardHeight = 96.0
	canvasCardGap    = 24.0
)

type canvasBounds struct {
	width  float32
	height float32
}

// nextCanvasPosition finds the first free grid cell in the current visible
// viewport. Cards use the same fixed screen dimensions as canvasWorkspace.
func nextCanvasPosition(canvas *service.CanvasData, viewport service.Viewport, width, height float32) (float64, float64, error) {
	if canvas == nil || !validViewport(viewport) || width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("cannot place asset in an invalid canvas viewport")
	}
	zoom := viewport.Zoom
	cellWidth := (canvasCardWidth + canvasCardGap) / zoom
	cellHeight := (canvasCardHeight + canvasCardGap) / zoom
	columns := int(float64(width) / (canvasCardWidth + canvasCardGap))
	rows := int(float64(height) / (canvasCardHeight + canvasCardGap))
	if columns < 1 || rows < 1 {
		return 0, 0, fmt.Errorf("no free canvas space in the current viewport")
	}
	startX := -viewport.X/zoom + canvasCardGap/zoom
	startY := -viewport.Y/zoom + canvasCardGap/zoom
	for row := 0; row < rows; row++ {
		for column := 0; column < columns; column++ {
			x := startX + float64(column)*cellWidth
			y := startY + float64(row)*cellHeight
			if !overlapsPlacedCard(canvas, x, y, canvasCardWidth/zoom, canvasCardHeight/zoom, zoom) {
				return x, y, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("no free canvas space in the current viewport")
}

func overlapsPlacedCard(canvas *service.CanvasData, x, y, width, height, zoom float64) bool {
	for _, item := range canvas.Images {
		if !item.Placed {
			continue
		}
		itemWidth, itemHeight := canvasCardWidth/zoom, canvasCardHeight/zoom
		if x < item.CanvasX+itemWidth && x+width > item.CanvasX &&
			y < item.CanvasY+itemHeight && y+height > item.CanvasY {
			return true
		}
	}
	return false
}
