package nativeui

import (
	"context"

	"loom/internal/repoapp"
	"loom/internal/service"
)

// Refresh the current catalog and layout without discovery, Trash retention,
// or dimension repair on unrelated files. The caller owns the canvas copy.
func loadWorkspaceAfterMediaImport(ctx context.Context, repository repoapp.Repository, canvas service.CanvasData, ids []int64) (*WorkspaceData, error) {
	images := &service.ImageService{}
	getCanvas := func(path string) (*service.CanvasData, error) {
		known := make(map[int64]bool, len(canvas.Images))
		for _, image := range canvas.Images {
			known[image.ID] = true
		}
		change, err := readCanvasAssetChange(images, path, ids, known, images.GetLayoutSnapshot)
		if err != nil {
			return nil, err
		}
		canvas.Images = append(canvas.Images, change.images...)
		if err := joinCanvasLayout(&canvas, change.layout); err != nil {
			return nil, err
		}
		return &canvas, nil
	}
	return loadWorkspaceContextWithSettings(ctx, repository, service.ListImagesContext, images.GetViewport, (&service.SettingsService{}).Get, getCanvas)
}
