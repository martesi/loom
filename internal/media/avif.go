package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"io"
	"os"

	"github.com/gen2brain/gav1d/avif"
)

const (
	maxAVIFStillBytes        = 8 << 20
	maxAVIFStillAxis         = 4096
	maxAVIFStillPixels       = 8 << 20
	legacySelectedAVIFPixels = (96 << 20) / 8
)

// Use an in-process header read for ordinary still AVIF. Keep FFprobe's
// transform and track interpretation for files with other layouts.
func avifStillDimensions(ctx context.Context, path string) (Dimensions, bool) {
	if ctx.Err() != nil {
		return Dimensions{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxAVIFStillBytes {
		return Dimensions{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return Dimensions{}, false
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxAVIFStillBytes {
		return Dimensions{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxAVIFStillBytes+1))
	if err != nil || int64(len(data)) != info.Size() || ctx.Err() != nil {
		return Dimensions{}, false
	}
	cfg, ok := avifStillConfig(data)
	return Dimensions{Width: cfg.Width, Height: cfg.Height}, ok
}

func avifStillConfig(data []byte) (image.Config, bool) {
	return avifStillConfigWithinBudget(data, maxAVIFStillPixels, false)
}

func avifStillConfigWithinBudget(data []byte, pixelLimit int, selected bool) (image.Config, bool) {
	if len(data) < 16 || (!selected && len(data) > maxAVIFStillBytes) || string(data[4:12]) != "ftypavif" {
		return image.Config{}, false
	}
	ftyp := binary.BigEndian.Uint32(data[:4])
	if ftyp < 16 || uint64(ftyp) > uint64(len(data)) {
		return image.Config{}, false
	}
	if !avifStillLayout(data[16:ftyp], data[ftyp:]) {
		return image.Config{}, false
	}
	cfg, err := avif.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > pixelLimit/cfg.Height {
		return image.Config{}, false
	}
	if !selected && (cfg.Width > maxAVIFStillAxis || cfg.Height > maxAVIFStillAxis) {
		return image.Config{}, false
	}
	return cfg, true
}

// DecodeAVIFStill handles bounded ordinary 8-bit stills, including alpha.
// An unsupported file returns nil so the caller can keep its legacy renderer.
func DecodeAVIFStill(data []byte) image.Image {
	return decodeAVIFStillWithinBudget(data, maxAVIFStillPixels, false)
}

// DecodeSelectedAVIFStill uses the caller's selected decoder working budget.
// Posters retain their smaller, separate admission rules.
func DecodeSelectedAVIFStill(data []byte, pixelLimit int) image.Image {
	img := decodeAVIFStillWithinBudget(data, pixelLimit, true)
	// Opaque NRGBA is already premultiplied. Share the decoded pixels
	// with the native bitmap rather than allocating a second frame.
	if pixels, ok := img.(*image.NRGBA); ok && pixels.Opaque() {
		return &image.RGBA{Pix: pixels.Pix, Stride: pixels.Stride, Rect: pixels.Rect}
	}
	return img
}

func decodeAVIFStillWithinBudget(data []byte, pixelLimit int, selected bool) image.Image {
	cfg, ok := avifStillConfigWithinBudget(data, pixelLimit, selected)
	if !ok {
		return nil
	}
	if selected {
		pixelLimit, ok = selectedAVIFFrameBudget(data, cfg.Width, cfg.Height, pixelLimit)
		if !ok {
			return nil
		}
	}
	img, ci, err := avif.DecodeColor(bytes.NewReader(data), avif.Options{FrameSizeLimit: pixelLimit})
	if err != nil || img == nil || img.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) ||
		len(ci.ICCP) != 0 || ci.Transfer == 16 || ci.Transfer == 18 {
		return nil
	}
	if _, ok := img.(*image.NRGBA); !ok {
		return nil
	}
	return img
}

// SelectedAVIFSupportsExpandedBudget preserves legacy eligible layouts while
// admitting only one verified frame for the wider selected decoding budget.
func SelectedAVIFSupportsExpandedBudget(data []byte, width, height int) bool {
	_, ok := selectedAVIFFrameBudget(data, width, height, legacySelectedAVIFPixels)
	// With a proved single picture the caller's expanded allocation budget,
	// not the prior pixel limit, determines its dimensions.
	return ok
}

func selectedAVIFFrameBudget(data []byte, width, height, pixelLimit int) (int, bool) {
	if width <= 0 || height <= 0 {
		return 0, false
	}
	if avifSingleSelectedPicture(data) {
		return pixelLimit, true
	}
	// A file can declare a small canvas while its coded frames are larger.
	// Do not pass the wider AV1 allocation limit to an unproven item.
	pixelLimit = min(pixelLimit, legacySelectedAVIFPixels)
	return pixelLimit, len(data) <= maxAVIFStillBytes && width <= maxAVIFStillAxis &&
		height <= maxAVIFStillAxis && width <= pixelLimit/height
}
