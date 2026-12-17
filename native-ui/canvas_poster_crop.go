package nativeui

import (
	"context"
	"errors"
	"image"
	"math"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasPosterCrop struct {
	source, output image.Point
	pixels         image.Rectangle
	destination    ui.Rect // DIPs relative to the inner poster element.
}

const (
	canvasPosterTileSide        = 2048
	canvasPosterBatchTileLimit  = 8
	canvasPosterBatchPixelLimit = 16 << 20
)

// A visible crop has one continuous output plane. Subdivide that plane,
// rather than independently rounding each tile's sampling phase.
func (c canvasPosterCrop) tiles() []image.Rectangle {
	// The visible crop never samples more than the source or the viewport;
	// the byte/count limits apply per lookup, not to its whole draw plane.
	if c.output.X <= 0 || c.output.Y <= 0 || c.output.X > c.pixels.Dx() || c.output.Y > c.pixels.Dy() {
		return nil
	}
	var tiles []image.Rectangle
	for y := 0; y < c.output.Y; {
		y1 := y + min(canvasPosterTileSide, c.output.Y-y)
		for x := 0; x < c.output.X; {
			x1 := x + min(canvasPosterTileSide, c.output.X-x)
			tiles = append(tiles, image.Rect(x, y, x1, y1))
			x = x1
		}
		y = y1
	}
	return tiles
}

func (c canvasPosterCrop) tileBatches() [][]image.Rectangle {
	tiles := c.tiles()
	var batches [][]image.Rectangle
	var bounds image.Rectangle
	start, pixels := 0, 0
	for i, tile := range tiles {
		area := tile.Dx() * tile.Dy()
		union := bounds.Union(tile)
		if i-start == canvasPosterBatchTileLimit || pixels+area > canvasPosterBatchPixelLimit || !c.tileDecodePlaneFits(union) {
			batches = append(batches, tiles[start:i])
			start, pixels = i, 0
			union = tile
		}
		pixels += area
		bounds = union
	}
	if start < len(tiles) {
		batches = append(batches, tiles[start:])
	}
	return batches
}

func (c canvasPosterCrop) tileDecodePlaneFits(bounds image.Rectangle) bool {
	if c.pixels.Size() != c.output {
		return true // Native region narrowing is exact at 1:1 only.
	}
	// Native JPEG decodes the bounding plane, including unused gaps.
	// TurboJPEG additionally rounds the left edge back by at most 31
	// pixels (maximum MCU width 32; all other MCU widths divide 32).
	width := int64(bounds.Dx()) + int64((c.pixels.Min.X+bounds.Min.X)%32)
	return width*int64(bounds.Dy()) <= canvasPosterBatchPixelLimit
}

var errCanvasPosterSourceChanged = errors.New("visible Canvas crop source changed between tile batches")
var errCanvasPosterTileRaster = errors.New("visible Canvas crop returned an invalid tile raster")

// Assemble only a complete frame from the same verified source revision.
// Cancelled or mismatched batches discard every tile staged so far.
func (c canvasPosterCrop) lookupTiles(ctx context.Context, req service.PreviewRequest,
	lookup func([]image.Rectangle, bool) (service.PreviewResult, []*image.RGBA, error),
) (service.PreviewResult, []canvasPosterTileRaster, error) {
	batches := c.tileBatches()
	var result service.PreviewResult
	var frame []canvasPosterTileRaster
	var revision string
	for _, batch := range batches {
		if err := ctx.Err(); err != nil {
			result.Outcome = service.PreviewCanceled
			return result, nil, err
		}
		var images []*image.RGBA
		var err error
		result, images, err = lookup(batch, len(batches) == 1)
		if !result.CleanupFailed && (errors.Is(err, service.ErrCanvasCropSourceSize) ||
			revision != "" && result.Outcome == service.PreviewMiss && !result.Diagnostic.Present()) {
			result.Outcome = service.PreviewCanceled
			return result, nil, errors.Join(errCanvasPosterSourceChanged, err)
		}
		if err != nil || result.CleanupFailed || result.Outcome != service.PreviewReady {
			return result, nil, err
		}
		if err := ctx.Err(); err != nil {
			result.Outcome = service.PreviewCanceled
			return result, nil, err
		}
		if !canvasPosterResultIdentityMatches(req, result) || result.Revision == "" || revision != "" && result.Revision != revision {
			result.Outcome = service.PreviewCanceled
			return result, nil, errCanvasPosterSourceChanged
		}
		revision = result.Revision
		if len(images) != len(batch) {
			result.Outcome = service.PreviewFailed
			return result, nil, errCanvasPosterTileRaster
		}
		for i, tile := range batch {
			if images[i] == nil || images[i].Bounds() != (image.Rectangle{Max: tile.Size()}) {
				result.Outcome = service.PreviewFailed
				return result, nil, errCanvasPosterTileRaster
			}
			frame = append(frame, canvasPosterTileRaster{pixels: images[i], destination: c.tileDestination(tile)})
		}
	}
	return result, frame, nil
}

func (c canvasPosterCrop) tileDestination(tile image.Rectangle) ui.Rect {
	// Calculate shared edges from identical output coordinates so the
	// renderer's device-pixel snapping cannot create a seam at a split.
	edge := func(pixel, extent int, origin, size float32) float32 {
		return origin + float32(pixel)*size/float32(extent)
	}
	x0 := edge(tile.Min.X, c.output.X, c.destination.X, c.destination.W)
	x1 := edge(tile.Max.X, c.output.X, c.destination.X, c.destination.W)
	y0 := edge(tile.Min.Y, c.output.Y, c.destination.Y, c.destination.H)
	y1 := edge(tile.Max.Y, c.output.Y, c.destination.Y, c.destination.H)
	return ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

type canvasPosterTileRaster struct {
	pixels      *image.RGBA
	destination ui.Rect
}

type canvasPosterTilePaint struct {
	bitmap      *ui.Bitmap
	destination ui.Rect
}

// A Canvas card covers its inner one-DIP inset, matching canvasPosterCard.
// Crop the oriented source to the visible part of that cover projection.
func canvasPosterCropForView(card, host ui.Rect, source image.Point, backingScale float32) (canvasPosterCrop, bool) {
	for _, f := range [...]float32{card.X, card.Y, card.W, card.H, host.W, host.H, backingScale} {
		if !finiteCanvasBound(f) {
			return canvasPosterCrop{}, false
		}
	}
	if source.X <= 0 || source.Y <= 0 || card.W <= 2 || card.H <= 2 || host.W <= 0 || host.H <= 0 || backingScale <= 0 {
		return canvasPosterCrop{}, false
	}
	x, y := float64(card.X)+1, float64(card.Y)+1
	w, h := float64(card.W)-2, float64(card.H)-2
	sw, sh := float64(source.X), float64(source.Y)
	cover := max(w/sw, h/sh)
	samplesPerSourcePixel := min(1.0, cover*float64(backingScale))
	if max(sw, sh)*samplesPerSourcePixel <= 2048 {
		return canvasPosterCrop{}, false // the existing full-card tiers suffice
	}
	left, top := max(0, x), max(0, y)
	right, bottom := min(float64(host.W), x+w), min(float64(host.H), y+h)
	if right <= left || bottom <= top {
		return canvasPosterCrop{}, false
	}
	imageX, imageY := x+(w-sw*cover)/2, y+(h-sh*cover)/2
	lo := func(value, origin, size float64) int { return int(math.Floor(min(size, max(0, (value-origin)/cover)))) }
	hi := func(value, origin, size float64) int { return int(math.Ceil(min(size, max(0, (value-origin)/cover)))) }
	pixels := image.Rect(lo(left, imageX, sw), lo(top, imageY, sh), hi(right, imageX, sw), hi(bottom, imageY, sh))
	if pixels.Empty() {
		return canvasPosterCrop{}, false
	}
	return canvasPosterCrop{
		source: source, pixels: pixels,
		output: image.Pt(int(math.Ceil(float64(pixels.Dx())*samplesPerSourcePixel)), int(math.Ceil(float64(pixels.Dy())*samplesPerSourcePixel))),
		destination: ui.Rect{
			X: float32(imageX - x + float64(pixels.Min.X)*cover), Y: float32(imageY - y + float64(pixels.Min.Y)*cover),
			W: float32(float64(pixels.Dx()) * cover), H: float32(float64(pixels.Dy()) * cover),
		},
	}, true
}
