package service

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"

	"loom/internal/media"
)

// JPEG decode plus oriented RGBA uses no more than two four-byte buffers
// at the selected-photo ceiling (twelve megapixels). The existing per-axis
// guard and the shared preview worker slots remain in effect.
const lightboxJPEGPixelLimit = (96 << 20) / 8

func decodeLightboxJPEG(data []byte) image.Image {
	orientation, err := media.JPEGOrientation(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	width, height := config.Width, config.Height
	if err != nil || width <= 0 || height <= 0 || width > maxPreviewAxis || height > maxPreviewAxis ||
		width > lightboxJPEGPixelLimit/height {
		return nil
	}
	pixels, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || pixels == nil || pixels.Bounds() != image.Rect(0, 0, width, height) {
		return nil
	}
	// Make the renderer-ready bitmap on the preview worker. Since MyGo
	// shares a tightly packed RGBA buffer, view and copy keep one image.
	view := pixels
	if orientation != 1 {
		view = orientedJPEG{pixels, orientation}
	}
	bounds := view.Bounds()
	oriented := image.NewRGBA(bounds)
	draw.Draw(oriented, bounds, view, image.Point{}, draw.Src)
	return oriented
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
