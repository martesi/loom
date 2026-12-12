package nativeui

import (
	"context"
	"fmt"

	"loom/internal/service"
)

func loadCanvasWithLayout(path string) (*service.CanvasData, error) {
	return loadCanvasWithLayoutContext(context.Background(), path)
}

func loadCanvasWithLayoutContext(ctx context.Context, path string) (*service.CanvasData, error) {
	images := &service.ImageService{}
	canvas, err := service.LoadCanvasContext(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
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

func readCanvasWithLayout(ctx context.Context, path string) (*service.CanvasData, error) {
	canvas, err := service.ReadCanvas(ctx, path)
	if err != nil {
		return nil, err
	}
	if err := joinCanvasLayout(canvas, canvas.Layout); err != nil {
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

// Geometry replay needs persisted rectangles and projection settings, not
// discovery. Apply them to the currently mounted Canvas metadata and camera.
func (d *Desktop) installCanvasGeometryOnUI(layout *service.LayoutSnapshot, projection *workspaceProjection) error {
	w := d.workspace
	if w.Canvas == nil {
		return fmt.Errorf("canvas is unavailable; reload canvas")
	}
	next := *w.Canvas
	if err := joinCanvasLayout(&next, layout); err != nil {
		return err
	}
	w.Canvas = &next
	placed := make(map[int64]bool, len(layout.Images))
	for _, node := range layout.Images {
		placed[node.ID] = node.Geometry.X != nil && node.Geometry.Y != nil
	}
	refreshPlacement := func(rows []service.LibraryRow) {
		for i := range rows {
			if onCanvas, found := placed[rows[i].ID]; found {
				rows[i].Placed = onCanvas
			}
		}
	}
	refreshPlacement(w.Assets)
	refreshPlacement(w.ArchivedAssets)
	if d.assetFolder != nil {
		refreshPlacement(d.assetFolder.rows)
	}
	w.relations = buildRelationshipIndex(&next, w.Assets)
	if projection != nil {
		if w.Mode != projection.mode {
			w.restoredEdit = nil
			w.canvasEditPoses = nil
			d.canvasMarquee = nil
		}
		w.Mode, w.LayoutWidthSetting = projection.mode, projection.layoutWidth
		w.restoredView = projection.savedView
		w.CanvasLayoutWidth = projection.canvasLayoutWidth
		w.ConfiguredGroupSpacing, w.GroupSpacing = projection.configuredGroupSpacing, projection.groupSpacing
		d.reconcileSelectionAfterReload(w)
	}
	d.bumpPaletteContextOnUI()
	return nil
}
