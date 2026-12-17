package nativeui

import (
	"context"
	"image"
	"image/draw"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	xdraw "golang.org/x/image/draw"

	"loom/internal/service"
)

// TurboJPEG 3 API constants from turbojpeg.h.
const (
	tjDecompressInit = 1
	tjRGBA           = 7
	tjStopOnWarning  = 0
	tjSubsampling    = 4
	tjWidth          = 5
	tjHeight         = 6
	tjColorSpace     = 8
	tjGray           = 2
	tjScanLimit      = 13
	tjMaxPixels      = 24
)

type turboJPEGRegion struct{ X, Y, Width, Height int32 }

type lightboxTurboJPEG struct {
	init       func(int32) uintptr
	destroy    func(uintptr)
	set        func(uintptr, int32, int32) int32
	get        func(uintptr, int32) int32
	header     func(uintptr, *byte, uintptr) int32
	cropRegion func(uintptr, turboJPEGRegion) int32
	decompress func(uintptr, *byte, uintptr, *byte, int32, int32) int32
}

var loadLightboxTurboJPEG = sync.OnceValue(func() *lightboxTurboJPEG {
	library, err := purego.Dlopen("libturbojpeg.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	tj := &lightboxTurboJPEG{}
	for _, entry := range []struct {
		name        string
		destination any
	}{
		{"tj3Init", &tj.init}, {"tj3Destroy", &tj.destroy}, {"tj3Set", &tj.set},
		{"tj3Get", &tj.get}, {"tj3DecompressHeader", &tj.header}, {"tj3Decompress8", &tj.decompress},
	} {
		symbol, err := purego.Dlsym(library, entry.name)
		if err != nil {
			_ = purego.Dlclose(library)
			return nil // Older libraries keep the portable Go decoder.
		}
		purego.RegisterFunc(entry.destination, symbol)
	}
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		if symbol, err := purego.Dlsym(library, "tj3SetCroppingRegion"); err == nil {
			purego.RegisterFunc(&tj.cropRegion, symbol)
		}
	}
	// Functions remain valid until the process exits.
	return tj
})

func lightboxPlatformJPEG() service.OriginalJPEGDecoder {
	if tj := loadLightboxTurboJPEG(); tj != nil {
		return tj.decode
	}
	return nil
}

func (tj *lightboxTurboJPEG) open(ctx context.Context, data []byte, width, height, orientation int) uintptr {
	const maxPixels = 24_000_000
	// The caller already checked the source identity and profile. Keep
	// rotation and CMYK on Go pending native parity measurements.
	if ctx.Err() != nil || orientation != 1 || len(data) == 0 || width < 1 || height < 1 ||
		width > 8192 || height > 8192 || width > maxPixels/height {
		return 0
	}
	handle := tj.init(tjDecompressInit)
	if handle == 0 {
		return 0
	}
	if tj.set(handle, tjStopOnWarning, 1) != 0 || tj.set(handle, tjScanLimit, 64) != 0 ||
		tj.set(handle, tjMaxPixels, maxPixels) != 0 || tj.header(handle, &data[0], uintptr(len(data))) != 0 {
		tj.destroy(handle)
		return 0
	}
	format := tj.get(handle, tjColorSpace)
	if format < 0 || format > tjGray || int(tj.get(handle, tjWidth)) != width ||
		int(tj.get(handle, tjHeight)) != height || ctx.Err() != nil {
		tj.destroy(handle)
		return 0
	}
	return handle
}

func (tj *lightboxTurboJPEG) read(ctx context.Context, handle uintptr, data []byte, size image.Point) *image.RGBA {
	if ctx.Err() != nil {
		return nil
	}
	out := image.NewRGBA(image.Rectangle{Max: size})
	result := tj.decompress(handle, &data[0], uintptr(len(data)), &out.Pix[0], int32(out.Stride), tjRGBA)
	runtime.KeepAlive(data)
	runtime.KeepAlive(out)
	if result != 0 || ctx.Err() != nil {
		return nil
	}
	return out
}

func (tj *lightboxTurboJPEG) decode(ctx context.Context, data []byte, width, height, orientation int) image.Image {
	handle := tj.open(ctx, data, width, height, orientation)
	if handle == 0 {
		return nil
	}
	defer tj.destroy(handle)
	out := tj.read(ctx, handle, data, image.Pt(width, height))
	if out == nil {
		return nil
	}
	return out
}

func canvasPlatformJPEG() service.CanvasJPEGDecoder {
	if tj := loadLightboxTurboJPEG(); tj != nil && tj.cropRegion != nil {
		return tj.decodeCrop
	}
	return nil
}

func (tj *lightboxTurboJPEG) decodeCrop(ctx context.Context, data []byte, crop service.CanvasCrop, orientation int) (*image.RGBA, error) {
	return tj.decodeCropBounded(ctx, data, crop, orientation, 8<<20)
}

func (tj *lightboxTurboJPEG) decodeCropBounded(ctx context.Context, data []byte, crop service.CanvasCrop, orientation, cropPixels int) (*image.RGBA, error) {
	if tj.cropRegion == nil || crop.Rect.Empty() || !crop.Rect.In(image.Rectangle{Max: crop.SourceSize}) ||
		crop.OutputSize.X < 1 || crop.OutputSize.Y < 1 || crop.OutputSize.X > crop.Rect.Dx() ||
		crop.OutputSize.Y > crop.Rect.Dy() {
		return nil, nil
	}
	handle := tj.open(ctx, data, crop.SourceSize.X, crop.SourceSize.Y, orientation)
	if handle == 0 {
		return nil, ctx.Err()
	}
	defer tj.destroy(handle)
	// TurboJPEG requires an MCU-aligned left edge. Decode the small
	// surplus and trim it in RGB so odd pans never shift source pixels.
	mcuWidths := [...]int{8, 16, 16, 8, 8, 32, 8, 32, 16}
	sampling := tj.get(handle, tjSubsampling)
	if sampling < 0 || int(sampling) >= len(mcuWidths) {
		return nil, nil
	}
	x := crop.Rect.Min.X / mcuWidths[sampling] * mcuWidths[sampling]
	size := image.Pt(crop.Rect.Max.X-x, crop.Rect.Dy())
	// If the crop would still allocate nearly the entire image, let the
	// existing source/tile planner choose a smaller output.
	if size.X > cropPixels/size.Y {
		return nil, nil
	}
	region := turboJPEGRegion{int32(x), int32(crop.Rect.Min.Y), int32(size.X), int32(size.Y)}
	if tj.cropRegion(handle, region) != 0 {
		return nil, nil
	}
	pixels := tj.read(ctx, handle, data, size)
	if pixels == nil {
		return nil, ctx.Err()
	}
	if size == crop.OutputSize {
		return pixels, nil
	}
	source := image.Rect(crop.Rect.Min.X-x, 0, size.X, size.Y)
	out := image.NewRGBA(image.Rectangle{Max: crop.OutputSize})
	if source.Size() == crop.OutputSize {
		draw.Draw(out, out.Bounds(), pixels, source.Min, draw.Src)
	} else {
		var scale xdraw.Scaler = xdraw.ApproxBiLinear
		if int64(crop.OutputSize.X)*int64(source.Dy())*32 <= 64<<20 {
			scale = xdraw.CatmullRom
		}
		scale.Scale(out, out.Bounds(), pixels, source, draw.Src, nil)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, nil
}

func canvasPlatformJPEGTiles() service.CanvasJPEGTilesDecoder {
	if tj := loadLightboxTurboJPEG(); tj != nil && tj.cropRegion != nil {
		return tj.decodeTiles
	}
	return nil
}

func (tj *lightboxTurboJPEG) decodeTiles(ctx context.Context, data []byte, crop service.CanvasCrop, tiles []image.Rectangle, orientation int) ([]*image.RGBA, error) {
	crop, tiles = localJPEGTileRegion(crop, tiles)
	// Decode one visible plane, not one JPEG per tile. The temporary plane
	// dies here; each tile owns its tightly packed upload buffer.
	plane, err := tj.decodeCropBounded(ctx, data, crop, orientation, 16<<20)
	if err != nil || plane == nil {
		return nil, err
	}
	return tileJPEGPlane(ctx, plane, tiles)
}
