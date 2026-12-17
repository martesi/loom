package nativeui

import (
	"context"
	"image"
	"image/draw"

	"loom/internal/service"
)

func tileJPEGPlane(ctx context.Context, plane *image.RGBA, tiles []image.Rectangle) ([]*image.RGBA, error) {
	out := make([]*image.RGBA, 0, len(tiles))
	for _, tile := range tiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if tile.Empty() || !tile.In(plane.Bounds()) {
			return nil, nil
		}
		pixels := image.NewRGBA(image.Rectangle{Max: tile.Size()})
		draw.Draw(pixels, pixels.Bounds(), plane, tile.Min, draw.Src)
		out = append(out, pixels)
	}
	return out, ctx.Err()
}

// localJPEGTileRegion preserves exact 1:1 pixel phase without making
// a full-plane buffer for a subset of a very wide/tall visible viewport.
func localJPEGTileRegion(crop service.CanvasCrop, tiles []image.Rectangle) (service.CanvasCrop, []image.Rectangle) {
	if crop.OutputSize != crop.Rect.Size() || len(tiles) == 0 {
		return crop, tiles
	}
	bounds := tiles[0]
	for _, tile := range tiles[1:] {
		bounds = bounds.Union(tile)
	}
	if bounds == (image.Rectangle{Max: crop.OutputSize}) {
		return crop, tiles
	}
	crop.Rect = bounds.Add(crop.Rect.Min)
	crop.OutputSize = bounds.Size()
	local := make([]image.Rectangle, len(tiles))
	for i, tile := range tiles {
		local[i] = tile.Sub(bounds.Min)
	}
	return crop, local
}
