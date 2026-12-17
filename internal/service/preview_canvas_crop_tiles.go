package service

import (
	"context"
	"image"
	"image/draw"
	"math"
	"slices"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

const (
	maxCanvasCropTileAxis   = 2048
	maxCanvasCropTileCount  = 8
	maxCanvasCropTilePixels = 16 << 20
)

// CanvasJPEGTilesDecoder implements an optional authenticated JPEG crop in one
// decode. Coordinates are oriented and tiles partition the output plane. Each
// result must own tightly packed, zero-origin pixels ordered like tiles.
type CanvasJPEGTilesDecoder func(context.Context, []byte, CanvasCrop, []image.Rectangle, int) ([]*image.RGBA, error)

func (s *PreviewSession) LookupCanvasCropTiles(ctx context.Context, r PreviewRequest, crop CanvasCrop, tiles []image.Rectangle) (PreviewResult, []*image.RGBA, error) {
	return s.LookupCanvasCropTilesWithJPEGDecoder(ctx, r, crop, tiles, nil)
}

// LookupCanvasCropTilesWithJPEGDecoder publishes one complete visible frame or
// nothing. It returns only metadata in PreviewResult; bitmap order matches
// tiles. The verified source and its decoded frame are shared across the batch.
func (s *PreviewSession) LookupCanvasCropTilesWithJPEGDecoder(ctx context.Context, r PreviewRequest, crop CanvasCrop,
	tiles []image.Rectangle, decoder CanvasJPEGTilesDecoder,
) (PreviewResult, []*image.RGBA, error) {
	return s.lookupCanvasCropTiles(ctx, r, crop, tiles, decoder, true)
}

// LookupCanvasCropTileSubset returns a verified subset on the same global
// output plane. Assemble only batches with identical nonempty Revision and
// the same request identity; a ready batch alone is not a ready full frame.
func (s *PreviewSession) LookupCanvasCropTileSubset(ctx context.Context, r PreviewRequest, crop CanvasCrop,
	tiles []image.Rectangle,
) (PreviewResult, []*image.RGBA, error) {
	return s.LookupCanvasCropTileSubsetWithJPEGDecoder(ctx, r, crop, tiles, nil)
}

func (s *PreviewSession) LookupCanvasCropTileSubsetWithJPEGDecoder(ctx context.Context, r PreviewRequest, crop CanvasCrop,
	tiles []image.Rectangle, decoder CanvasJPEGTilesDecoder,
) (PreviewResult, []*image.RGBA, error) {
	return s.lookupCanvasCropTiles(ctx, r, crop, tiles, decoder, false)
}

func (s *PreviewSession) lookupCanvasCropTiles(ctx context.Context, r PreviewRequest, crop CanvasCrop,
	tiles []image.Rectangle, decoder CanvasJPEGTilesDecoder, complete bool,
) (PreviewResult, []*image.RGBA, error) {
	valid := validCanvasCropTileBatch(crop, tiles, complete)
	if valid {
		tiles = slices.Clone(tiles)
	}
	var output []*image.RGBA
	var accelerated canvasCropAcceleration
	if decoder != nil {
		accelerated = func(ctx context.Context, data []byte, orientation int) (bool, error) {
			pixels, err := decoder(ctx, data, crop, slices.Clone(tiles), orientation)
			if err != nil || pixels == nil {
				return false, err
			}
			if len(pixels) != len(tiles) {
				return false, errInvalidPreviewImage
			}
			for i, p := range pixels {
				if !validCanvasCropRGBA(p, tiles[i].Size()) {
					return false, errInvalidPreviewImage
				}
			}
			output = pixels
			return true, nil
		}
	}
	result, err := s.lookupVerifiedCanvasCrop(ctx, r, valid, func(work context.Context, data []byte, ext string) error {
		return decodeCanvasCropSource(work, data, ext, crop, accelerated, func(ctx context.Context, src image.Image) error {
			var err error
			output, err = drawCanvasCropTiles(ctx, src, crop, tiles)
			return err
		})
	})
	if err != nil || result.Outcome != PreviewReady {
		return result, nil, err
	}
	return result, output, nil
}

func validCanvasCropTiles(c CanvasCrop, tiles []image.Rectangle) bool {
	return validCanvasCropTileBatch(c, tiles, true)
}

func validCanvasCropTileBatch(c CanvasCrop, tiles []image.Rectangle, complete bool) bool {
	src, dst := c.SourceSize, c.OutputSize
	if len(tiles) == 0 || len(tiles) > maxCanvasCropTileCount ||
		src.X <= 0 || src.Y <= 0 || src.X > lightboxJPEGPlatformAxis || src.Y > lightboxJPEGPlatformAxis ||
		c.Rect.Empty() || !c.Rect.In(image.Rectangle{Max: src}) ||
		dst.X <= 0 || dst.Y <= 0 || dst.X > math.MaxInt32 || dst.Y > math.MaxInt32 {
		return false
	}
	// Limit the raster allocated by this call, not the shared output plane.
	// Int64 arithmetic also protects large virtual planes on 32-bit systems.
	var covered int64
	for i, t := range tiles {
		if t.Empty() || !t.In(image.Rectangle{Max: dst}) || t.Dx() > maxCanvasCropTileAxis || t.Dy() > maxCanvasCropTileAxis {
			return false
		}
		for _, prior := range tiles[:i] {
			if prior.Overlaps(t) {
				return false
			}
		}
		covered += int64(t.Dx()) * int64(t.Dy())
		if covered > maxCanvasCropTilePixels {
			return false
		}
	}
	return !complete || covered == int64(dst.X)*int64(dst.Y)
}

func drawCanvasCropTiles(ctx context.Context, src image.Image, c CanvasCrop, tiles []image.Rectangle) ([]*image.RGBA, error) {
	var output []*image.RGBA
	sx, sy := float64(c.OutputSize.X)/float64(c.Rect.Dx()), float64(c.OutputSize.Y)/float64(c.Rect.Dy())
	transform := f64.Aff3{sx, 0, -sx * float64(c.Rect.Min.X), 0, sy, -sy * float64(c.Rect.Min.Y)}
	// On larger frames the inexpensive interpolator keeps the work bounded.
	// Each tile uses the same global transform and matching native Rect.
	var scaler xdraw.Transformer = xdraw.CatmullRom
	if int64(c.OutputSize.X)*int64(c.OutputSize.Y) > maxPreviewPixels {
		scaler = xdraw.ApproxBiLinear
	}
	for _, tile := range tiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst := image.NewRGBA(tile)
		if c.Rect.Size() == c.OutputSize {
			draw.Draw(dst, tile, src, tile.Min.Add(c.Rect.Min), draw.Src)
		} else {
			scaler.Transform(dst, transform, src, c.Rect, draw.Src, nil)
		}
		dst.Rect = image.Rectangle{Max: tile.Size()}
		output = append(output, dst)
	}
	return output, ctx.Err()
}
