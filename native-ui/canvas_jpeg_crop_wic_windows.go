package nativeui

import (
	"context"
	"image"
	"image/draw"

	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
)

// canvasPlatformJPEG is the optional Windows registration for the
// CanvasJPEGDecoder callback. It does not replace the Lightbox callback.
func canvasPlatformJPEG() service.CanvasJPEGDecoder {
	if lightboxPlatformJPEG() == nil {
		return nil
	}
	return decodeCanvasJPEGWIC
}

func decodeCanvasJPEGWIC(ctx context.Context, data []byte, crop service.CanvasCrop, orientation int) (*image.RGBA, error) {
	return decodeCanvasJPEGWICBounded(ctx, data, crop, orientation, 4096, 8<<20)
}

func decodeCanvasJPEGWICBounded(ctx context.Context, data []byte, crop service.CanvasCrop, orientation, maxAxis, maxPixels int) (*image.RGBA, error) {
	// Public service admission verifies input size, format, ICC, EXIF and
	// source identity before handing detached bytes to this callback.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source, out := crop.SourceSize, crop.OutputSize
	if source.X < 1 || source.Y < 1 || source.X > 8192 || source.Y > 8192 ||
		source.X > 24_000_000/source.Y || crop.Rect.Empty() || !crop.Rect.In(image.Rectangle{Max: source}) ||
		out.X < 1 || out.Y < 1 || out.X > maxAxis || out.Y > maxAxis || out.X > maxPixels/out.Y {
		return nil, service.ErrCanvasCropBounds
	}
	if crop.Rect.Size() != out && crop.Rect.Dx()*crop.Rect.Dy()+out.X*out.Y > (96<<20)/4 {
		return nil, nil // Let the existing portable path try without two large RGBA buffers.
	}
	w, h := source.X, source.Y
	if orientation >= 5 {
		w, h = h, w
	}
	visible := decodeWICJPEGRect(ctx, data, w, h, orientation, &crop.Rect)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if visible == nil || visible.Bounds().Size() == out {
		return visible, nil
	}
	// Keep the Canvas fallback's interpolation and scratch-memory threshold.
	dst := image.NewRGBA(image.Rectangle{Max: out})
	var scaler xdraw.Scaler = xdraw.ApproxBiLinear
	if int64(out.X)*int64(visible.Bounds().Dy())*32 <= 64<<20 {
		scaler = xdraw.CatmullRom
	}
	scaler.Scale(dst, dst.Bounds(), visible, visible.Bounds(), draw.Src, nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return dst, nil
}

func canvasPlatformJPEGTiles() service.CanvasJPEGTilesDecoder {
	if lightboxPlatformJPEG() == nil {
		return nil
	}
	return func(ctx context.Context, data []byte, crop service.CanvasCrop, tiles []image.Rectangle, orientation int) ([]*image.RGBA, error) {
		crop, tiles = localJPEGTileRegion(crop, tiles)
		plane, err := decodeCanvasJPEGWICBounded(ctx, data, crop, orientation, 8192, 16<<20)
		if err != nil || plane == nil {
			return nil, err
		}
		return tileJPEGPlane(ctx, plane, tiles)
	}
}
