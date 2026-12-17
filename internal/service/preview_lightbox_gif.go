package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"time"
)

const (
	lightboxGIFMaxFrames    = 120
	lightboxGIFCanvasPixels = 2 << 20
	lightboxGIFTotalPixels  = 12 << 20
)

type PreviewAnimation struct {
	Frames    []PreviewAnimationFrame
	LoopCount int // GIF convention: -1 plays once, 0 loops forever.
}

type PreviewAnimationFrame struct {
	Image *image.RGBA
	Delay time.Duration
}

// Count frames and bound every declared rectangle before DecodeAll allocates
// paletted images. The composited frames also have to fit one aggregate cap.
func admitLightboxGIF(data []byte) bool {
	if len(data) < 13 || (string(data[:6]) != "GIF87a" && string(data[:6]) != "GIF89a") {
		return false
	}
	u16 := func(data []byte) int { return int(binary.LittleEndian.Uint16(data)) }
	w, h := u16(data[6:8]), u16(data[8:10])
	if w == 0 || h == 0 || w > lightboxOriginalPixelBudget(data)/h {
		return false
	}
	tableSize := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (1 + (flags & 7))
	}
	at := 13 + tableSize(data[10])
	frames := 0
	for at < len(data) {
		block := data[at]
		at++
		switch block {
		case 0x3b: // Trailer.
			return frames > 0
		case 0x21: // Extension.
			if at >= len(data) {
				return false
			}
			label := data[at]
			at++
			// Match image/gif's fixed headers before the sub-block walker.
			switch label {
			case 0x01: // Plain Text.
				if len(data)-at < 13 || data[at] != 12 {
					return false
				}
				at += 13
			case 0xf9: // Graphic Control has no following data sub-blocks.
				if len(data)-at < 6 || data[at] != 4 || data[at+5] != 0 {
					return false
				}
				at += 6
				continue
			case 0xff: // Application.
				if at >= len(data) || (data[at] != 10 && data[at] != 11) {
					return false
				}
				at += 1 + int(data[at])
			case 0xfe: // Comment consists entirely of data sub-blocks.
			default:
				return false
			}
		case 0x2c: // Image descriptor, local color table, LZW code size.
			if len(data)-at < 9 {
				return false
			}
			x, y := u16(data[at:at+2]), u16(data[at+2:at+4])
			fw, fh := u16(data[at+4:at+6]), u16(data[at+6:at+8])
			if fw == 0 || fh == 0 || fw > w-x || fh > h-y {
				return false
			}
			frames++
			// A single frame has the same allocation budget as other selected
			// stills. Only animation retains the multi-frame compositing limits.
			if frames > 1 && (!validPreviewDimensions(w, h) || w*h > lightboxGIFCanvasPixels ||
				frames > lightboxGIFMaxFrames || frames > lightboxGIFTotalPixels/(w*h)) {
				return false
			}
			at += 9 + tableSize(data[at+8])
			if at >= len(data) || data[at] < 2 || data[at] > 8 {
				return false
			}
			at++
		default:
			return false
		}
		for {
			if at >= len(data) {
				return false
			}
			n := int(data[at])
			at += n + 1
			if n == 0 {
				break
			}
		}
	}
	return false
}

func decodeLightboxGIF(ctx context.Context, data []byte) *PreviewAnimation {
	if !admitLightboxGIF(data) || ctx.Err() != nil {
		return nil
	}
	decoded, err := gif.DecodeAll(renditionSourceReader{ctx, bytes.NewReader(data)})
	if err != nil {
		return nil
	}

	bounds := image.Rect(0, 0, decoded.Config.Width, decoded.Config.Height)
	palette, _ := decoded.Config.ColorModel.(color.Palette)
	var background color.Color = color.Transparent
	if index := int(decoded.BackgroundIndex); index < len(palette) {
		background = palette[index]
		// Preserve transparent animations from the first frame onward.
		for _, entry := range decoded.Image[0].Palette {
			if _, _, _, alpha := entry.RGBA(); alpha == 0 {
				background = color.Transparent
				break
			}
		}
	}
	clear := image.NewUniform(background)
	canvas := image.NewRGBA(bounds)
	draw.Draw(canvas, bounds, clear, image.Point{}, draw.Src)
	base := canvas
	animation := &PreviewAnimation{
		Frames:    make([]PreviewAnimationFrame, 0, len(decoded.Image)),
		LoopCount: decoded.LoopCount,
	}
	for i, frame := range decoded.Image {
		if ctx.Err() != nil {
			return nil
		}
		pixels := image.NewRGBA(bounds)
		draw.Draw(pixels, bounds, base, image.Point{}, draw.Src)
		draw.Draw(pixels, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		delay := time.Duration(decoded.Delay[i]) * 10 * time.Millisecond
		// Match browser handling of missing and one-centisecond delays.
		if delay < 20*time.Millisecond {
			delay = 100 * time.Millisecond
		}
		animation.Frames = append(animation.Frames, PreviewAnimationFrame{pixels, delay})
		switch decoded.Disposal[i] {
		case gif.DisposalPrevious:
			// Keep the pixels from before the disposed frame.
		case gif.DisposalBackground:
			draw.Draw(canvas, bounds, pixels, image.Point{}, draw.Src)
			draw.Draw(canvas, frame.Bounds(), clear, image.Point{}, draw.Src)
			base = canvas
		default:
			base = pixels
		}
	}
	return animation
}
