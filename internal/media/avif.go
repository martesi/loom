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
	maxAVIFStillBytes  = 8 << 20
	maxAVIFStillAxis   = 4096
	maxAVIFStillPixels = 8 << 20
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

func avifStillConfigWithinBudget(data []byte, pixelLimit int, allowExif bool) (image.Config, bool) {
	if len(data) < 16 || len(data) > maxAVIFStillBytes || string(data[4:12]) != "ftypavif" {
		return image.Config{}, false
	}
	ftyp := binary.BigEndian.Uint32(data[:4])
	if ftyp < 16 || uint64(ftyp) > uint64(len(data)) || bytes.Contains(data[16:ftyp], []byte("avis")) {
		return image.Config{}, false
	}
	// Detection can conservatively reject a still whose compressed data
	// happens to contain one of these tags. Do not replace the legacy
	// renderer for images with competing tracks or display transforms.
	for _, tag := range [...]string{"moov", "irot", "imir", "clap"} {
		if bytes.Contains(data[ftyp:], []byte(tag)) {
			return image.Config{}, false
		}
	}
	if !allowExif && bytes.Contains(data[ftyp:], []byte("Exif")) {
		return image.Config{}, false
	}
	cfg, err := avif.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxAVIFStillAxis || cfg.Height > maxAVIFStillAxis || cfg.Width > pixelLimit/cfg.Height {
		return image.Config{}, false
	}
	return cfg, true
}

// DecodeAVIFStill handles bounded ordinary 8-bit stills, including alpha.
// An unsupported file returns nil so the caller can keep its legacy renderer.
func DecodeAVIFStill(data []byte) image.Image {
	return decodeAVIFStillWithinBudget(data, maxAVIFStillPixels, false)
}

// DecodeSelectedAVIFStill allows the selected Lightbox image the same
// pixel budget as its JPEG and PNG paths. Posters retain their smaller cap.
func DecodeSelectedAVIFStill(data []byte) image.Image {
	// AVIF display transforms are container properties, not EXIF metadata.
	// Allow EXIF in the selected image without changing background previews.
	img := decodeAVIFStillWithinBudget(data, (96<<20)/8, true)
	// Opaque NRGBA is already premultiplied. Share the decoded pixels
	// with the native bitmap rather than allocating a second frame.
	if pixels, ok := img.(*image.NRGBA); ok && pixels.Opaque() {
		return &image.RGBA{Pix: pixels.Pix, Stride: pixels.Stride, Rect: pixels.Rect}
	}
	return img
}

func decodeAVIFStillWithinBudget(data []byte, pixelLimit int, allowExif bool) image.Image {
	cfg, ok := avifStillConfigWithinBudget(data, pixelLimit, allowExif)
	if !ok {
		return nil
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
