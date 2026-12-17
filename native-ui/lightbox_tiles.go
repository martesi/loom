package nativeui

import (
	"image"
	"image/draw"
	"math"

	"github.com/egoist/mygo/ui"
)

const lightboxTextureSide = 2048

type lightboxTile struct {
	bitmap *ui.Bitmap
	source ui.Rect
	offset image.Rectangle
}

type lightboxTiles struct {
	size  image.Point
	tiles []lightboxTile
}

func splitLightboxOriginal(img image.Image) *lightboxTiles {
	bounds := img.Bounds()
	size := bounds.Size()
	// MyGo scales textures beyond the device limit. A 1-pixel halo around
	// each tile keeps interpolation continuous without requesting a large texture.
	const tileSize = lightboxTextureSide - 2
	if size.X <= lightboxTextureSide && size.Y <= lightboxTextureSide {
		return nil
	}
	output := &lightboxTiles{size: size}
	for y := bounds.Min.Y; y < bounds.Max.Y; y += tileSize {
		for x := bounds.Min.X; x < bounds.Max.X; x += tileSize {
			core := image.Rect(x, y, x+tileSize, y+tileSize).Intersect(bounds)
			// Retain one sample on each interior edge so bilinear filtering
			// can interpolate to the neighboring tile without a visible seam.
			padded := core.Inset(-1).Intersect(bounds)
			var pixels image.Image
			if region, ok := img.(interface {
				SubImage(image.Rectangle) image.Image
			}); ok {
				pixels = region.SubImage(padded)
			} else {
				rgba := image.NewRGBA(padded)
				draw.Draw(rgba, padded, img, padded.Min, draw.Src)
				pixels = rgba
			}
			output.tiles = append(output.tiles, lightboxTile{
				bitmap: ui.NewBitmap(pixels),
				source: ui.Rect{X: float32(core.Min.X - padded.Min.X), Y: float32(core.Min.Y - padded.Min.Y),
					W: float32(core.Dx()), H: float32(core.Dy())},
				offset: core.Sub(bounds.Min),
			})
		}
	}
	return output
}

func (t *lightboxTiles) paint(p *ui.Painter, whole *ui.Bitmap, placement, stage ui.Rect) {
	dpr := p.Scale()
	if whole != nil && t.fitsWholeMip(placement, dpr) {
		// One globally minified image at fit scale: independent tile mipmaps
		// would be averaged at different phases along each boundary.
		p.Image(whole, placement, ui.Contain)
		return
	}

	// Every tile uses a single global transform from original pixels. Draw
	// source-sized rectangles before transforming so MyGo neither rounds each
	// destination nor computes an independent tile mip before compositing.
	device := func(v float32) float32 { return float32(math.Floor(float64(v*dpr) + .5)) }
	x, y := device(placement.X)/dpr, device(placement.Y)/dpr
	sx := (device(placement.X+placement.W)/dpr - x) / float32(t.size.X)
	sy := (device(placement.Y+placement.H)/dpr - y) / float32(t.size.Y)
	mapping := ui.Matrix{A: sx * dpr, D: sy * dpr, X: x, Y: y}
	for _, tile := range t.tiles {
		x0 := device(x+float32(tile.offset.Min.X)*sx) / dpr
		y0 := device(y+float32(tile.offset.Min.Y)*sy) / dpr
		x1 := device(x+float32(tile.offset.Max.X)*sx) / dpr
		y1 := device(y+float32(tile.offset.Max.Y)*sy) / dpr
		if x0 >= stage.X+stage.W || y0 >= stage.Y+stage.H || x1 <= stage.X || y1 <= stage.Y || x1 <= x0 || y1 <= y0 {
			continue
		}
		// Draw the halo and clip on shared device pixel edges. Otherwise
		// independently antialiased affine edges leak the stage at the seam.
		p.Clip(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, 0, func() {
			p.Transform(mapping, func() {
				w, h := tile.bitmap.Size()
				p.ImageRegion(tile.bitmap, ui.Rect{}, ui.Rect{
					X: (float32(tile.offset.Min.X) - tile.source.X) / dpr,
					Y: (float32(tile.offset.Min.Y) - tile.source.Y) / dpr,
					W: float32(w) / dpr, H: float32(h) / dpr,
				})
			})
		})
	}
}

func (t *lightboxTiles) fitsWholeMip(placement ui.Rect, dpr float32) bool {
	// Match MyGo's power-of-two mip levels, allowing two pixels for fit/
	// snapping so a rounding difference cannot select an oversized texture.
	shrink := min(float64(t.size.X)/float64(placement.W*dpr+2), float64(t.size.Y)/float64(placement.H*dpr+2))
	w, h := t.size.X, t.size.Y
	for shrink >= 2 && (w > lightboxTextureSide || h > lightboxTextureSide) {
		w, h = (w+1)/2, (h+1)/2
		shrink /= 2
	}
	return w <= lightboxTextureSide && h <= lightboxTextureSide
}
