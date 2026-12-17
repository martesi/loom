package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"

	"loom/internal/media"
)

func decodeLightboxJPEG(data []byte) image.Image {
	view := decodeOrientedJPEG(data)
	if view == nil {
		return nil
	}
	// MyGo shares a tightly packed RGBA buffer for view and copy.
	return rgbaLightboxJPEG(view)
}

func rgbaLightboxJPEG(view image.Image) image.Image {
	bounds := view.Bounds()
	oriented := image.NewRGBA(bounds)
	draw.Draw(oriented, bounds, view, image.Point{}, draw.Src)
	return oriented
}

func decodeOrientedJPEG(data []byte) image.Image {
	return decodeOrientedJPEGWithinBudget(data, lightboxSelectedStillPixelLimit)
}

func decodeOrientedJPEGWithinBudget(data []byte, pixelsLimit int) image.Image {
	orientation, err := media.JPEGOrientation(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	width, height := config.Width, config.Height
	if err != nil || width <= 0 || height <= 0 || width > maxPreviewAxis || height > maxPreviewAxis ||
		width > pixelsLimit/height {
		return nil
	}
	pixels, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || pixels == nil || pixels.Bounds() != image.Rect(0, 0, width, height) {
		return nil
	}
	if orientation != 1 {
		return orientedJPEG{pixels, orientation}
	}
	return pixels
}

type orientedJPEG struct {
	image.Image
	orientation int
}

func (img orientedJPEG) Bounds() image.Rectangle {
	size := img.Image.Bounds().Size()
	if img.orientation >= 5 {
		size.X, size.Y = size.Y, size.X
	}
	return image.Rectangle{Max: size}
}

func (img orientedJPEG) At(x, y int) color.Color {
	bounds := img.Image.Bounds()
	right, bottom := bounds.Dx()-1, bounds.Dy()-1
	switch img.orientation {
	case 2:
		x = right - x
	case 3:
		x, y = right-x, bottom-y
	case 4:
		y = bottom - y
	case 5:
		x, y = y, x
	case 6:
		x, y = y, bottom-x
	case 7:
		x, y = right-y, bottom-x
	case 8:
		x, y = right-y, x
	}
	return img.Image.At(x+bounds.Min.X, y+bounds.Min.Y)
}

// Only explicitly selected or visible stills can exceed the general decode
// budget. Share the large-JPEG lane across Canvas and Lightbox and hold it
// through conversion/resize, when both source and output can be live.
func tryLargePortableJPEG(ctx context.Context, data []byte, ext string, finish func(image.Image) image.Image) image.Image {
	if ext != ".jpg" && ext != ".jpeg" || len(data) > scannedPNGByteLimit || ctx.Err() != nil {
		return nil
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxPreviewAxis || cfg.Height > maxPreviewAxis ||
		cfg.Width <= lightboxSelectedStillPixelLimit/cfg.Height || !unprofiledJPEG(data) {
		return nil
	}
	select {
	case largeLightboxJPEGSlot <- struct{}{}:
		defer func() { <-largeLightboxJPEGSlot }()
	case <-ctx.Done():
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	pixels := decodeOrientedJPEGWithinBudget(data, maxPreviewAxis*maxPreviewAxis)
	if pixels == nil || ctx.Err() != nil {
		return nil
	}
	pixels = finish(pixels)
	if ctx.Err() != nil {
		return nil
	}
	return pixels
}

// JPEGs beyond the portable decoder's budget can use a platform codec
// with smaller working buffers. Keep this heavier work to one slide at a time.
var largeLightboxJPEGSlot = make(chan struct{}, 1)

const (
	lightboxJPEGPlatformPixels = 24_000_000
	lightboxJPEGPlatformAxis   = 8192
)

func tryLargeLightboxJPEG(ctx context.Context, data []byte, decode OriginalJPEGDecoder) image.Image {
	// Preserve the existing renderer for files with a color profile until
	// platform color-management parity is established.
	if len(data) > scannedPNGByteLimit || ctx.Err() != nil {
		return nil
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > lightboxJPEGPlatformAxis || cfg.Height > lightboxJPEGPlatformAxis ||
		cfg.Width > lightboxJPEGPlatformPixels/cfg.Height {
		return nil
	}
	if cfg.Width <= maxPreviewAxis && cfg.Height <= maxPreviewAxis &&
		cfg.Width <= lightboxSelectedStillPixelLimit/cfg.Height {
		return nil
	}
	if !unprofiledJPEG(data) {
		return nil
	}
	orientation, err := media.JPEGOrientation(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	select {
	case largeLightboxJPEGSlot <- struct{}{}:
		defer func() { <-largeLightboxJPEGSlot }()
	case <-ctx.Done():
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	img := decode(ctx, data, cfg.Width, cfg.Height, orientation)
	want := image.Pt(cfg.Width, cfg.Height)
	if orientation >= 5 {
		want.X, want.Y = want.Y, want.X
	}
	if img == nil || img.Bounds() != (image.Rectangle{Max: want}) || ctx.Err() != nil {
		return nil
	}
	return img
}

// A profile is an APP2 payload, not a substring in a comment or entropy
// data. Follow all scans so a profile between progressive scans is refused.
func unprofiledJPEG(data []byte) bool {
	return walkUnprofiledJPEG(data, nil)
}

func walkUnprofiledJPEG(data []byte, visit func(marker byte, payload []byte) bool) bool {
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		return false
	}
	data = data[2:]
	for {
		i := bytes.IndexByte(data, 0xff)
		if i < 0 {
			return false
		}
		data = data[i+1:]
		for len(data) != 0 && data[0] == 0xff {
			data = data[1:]
		}
		if len(data) == 0 {
			return false
		}
		marker := data[0]
		data = data[1:]
		switch {
		case marker == 0xd9:
			return true
		case marker == 0x00, marker == 0x01, marker >= 0xd0 && marker <= 0xd7:
			continue
		}
		if len(data) < 2 {
			return false
		}
		length := int(binary.BigEndian.Uint16(data))
		if length < 2 || length > len(data) {
			return false
		}
		if marker == 0xe2 && bytes.HasPrefix(data[2:length], []byte("ICC_PROFILE\x00")) {
			return false
		}
		if visit != nil && !visit(marker, data[2:length]) {
			return false
		}
		data = data[length:]
	}
}
