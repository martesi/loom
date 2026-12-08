package nativeui

import (
	"fmt"

	"loom/internal/service"
)

func loadCanvasWithLayout(path string) (*service.CanvasData, error) {
	images := &service.ImageService{}
	canvas, err := images.LoadCanvas(path)
	if err != nil {
		return nil, err
	}
	layout, err := images.GetLayoutSnapshot(path)
	if err != nil {
		return nil, fmt.Errorf("read canvas layout snapshot: %w", err)
	}
	if err := joinCanvasLayout(canvas, layout); err != nil {
		return nil, err
	}
	return canvas, nil
}

func joinCanvasLayout(canvas *service.CanvasData, layout *service.LayoutSnapshot) error {
	// Match Wails' joinSnapshot: metadata comes from discovery; dimensions,
	// nullable geometry and topology come from one authoritative snapshot.
	metadata := make(map[int64]service.ImageInfo, len(canvas.Images))
	for _, image := range canvas.Images {
		metadata[image.ID] = image
	}
	canvas.Images = make([]service.ImageInfo, 0, len(layout.Images))
	for _, node := range layout.Images {
		image, found := metadata[node.ID]
		if !found {
			return fmt.Errorf("canvas snapshot metadata missing for image %d; reload canvas", node.ID)
		}
		geometry := node.Geometry
		image.Width, image.Height = node.Width, node.Height
		image.Trashed = false
		image.Placed = geometry.X != nil && geometry.Y != nil
		image.CanvasX, image.CanvasY, image.CanvasW, image.CanvasH = 0, 0, 0, 0
		if image.Placed {
			image.CanvasX, image.CanvasY = *geometry.X, *geometry.Y
		}
		if geometry.W != nil && geometry.H != nil {
			image.CanvasW, image.CanvasH = *geometry.W, *geometry.H
		}
		canvas.Images = append(canvas.Images, image)
	}
	canvas.Relationships = layout.Relationships
	canvas.Layout = layout
	return nil
}
