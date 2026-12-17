package service

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"

	"loom/internal/media"
)

// Gray and standard YCbCr baseline allocate one padded sample byte per
// decoded component, with no whole-image progressive coefficient buffer.
// 48 MiB covers a 6000×4000 4:2:2 frame (or typical 4:2:0 at 36 MB);
// visible RGBA tiles retain their independent output limit.
const canvasBaselineJPEGPlaneLimit = 48 << 20

// Called only for authenticated Canvas stills in the existing single JPEG
// lane, after the native crop decoder is unavailable or declines.
func decodeCanvasLargeBaselineJPEG(ctx context.Context, data []byte, source image.Point) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > scannedPNGByteLimit {
		return nil, nil
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > lightboxJPEGPlatformAxis || cfg.Height > lightboxJPEGPlatformAxis ||
		cfg.ColorModel != color.GrayModel && cfg.ColorModel != color.YCbCrModel ||
		!canvasBaselineJPEGFits(data, cfg.Width, cfg.Height) {
		return nil, nil
	}
	orientation, err := media.JPEGOrientation(bytes.NewReader(data))
	if err != nil {
		return nil, nil
	}
	raw := image.Pt(cfg.Width, cfg.Height)
	oriented := raw
	if orientation >= 5 {
		oriented.X, oriented.Y = oriented.Y, oriented.X
	}
	if oriented != source {
		return nil, ErrCanvasCropSourceSize
	}
	pixels, err := jpeg.Decode(canvasJPEGContextReader{ctx, bytes.NewReader(data)})
	if cancel := ctx.Err(); cancel != nil {
		return nil, cancel
	}
	if err != nil || pixels == nil || pixels.Bounds() != (image.Rectangle{Max: raw}) {
		return nil, nil
	}
	if orientation != 1 {
		return orientedJPEG{pixels, orientation}, nil
	}
	return pixels, nil
}

type canvasJPEGContextReader struct {
	ctx context.Context
	src *bytes.Reader
}

func (r canvasJPEGContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func canvasBaselineJPEGFits(data []byte, w, h int) bool {
	components, scans := 0, 0
	var jfif, rgbIDs, adobeRGB bool
	// Color metadata can occur after DecodeConfig stops. Reject only a
	// final RGB conversion that would allocate a second full image.
	return walkUnprofiledJPEG(data, func(marker byte, payload []byte) bool {
		switch {
		case marker == 0xc0: // Baseline SOF: the padded MCU samples are the decode allocation/work.
			if components != 0 || len(payload) < 6 || payload[0] != 8 {
				return false
			}
			components = int(payload[5])
			switch {
			case components == 1 && len(payload) == 9:
				return canvasJPEGPlaneBytes(w, h, 1, 1, 1) <= canvasBaselineJPEGPlaneLimit
			case components == 3 && len(payload) == 15 && payload[10] == 0x11 && payload[13] == 0x11:
				rgbIDs = payload[6] == 'R' && payload[9] == 'G' && payload[12] == 'B'
				hv := payload[7]
				if hv != 0x11 && hv != 0x12 && hv != 0x21 && hv != 0x22 {
					return false
				}
				hx, vy := int(hv>>4), int(hv&15)
				return canvasJPEGPlaneBytes(w, h, hx, vy, hx*vy+2) <= canvasBaselineJPEGPlaneLimit
			default:
				return false
			}
		case marker > 0xc0 && marker <= 0xcf && marker != 0xc4:
			return false // Progressive, extended/sequential and arithmetic sources keep prior policy.
		case marker == 0xda:
			scans++
			return scans == 1 && components > 0 && len(payload) == 4+2*components && int(payload[0]) == components
		case marker == 0xe0 && len(payload) >= 5:
			jfif = bytes.HasPrefix(payload, []byte("JFIF\x00"))
		case marker == 0xee && len(payload) >= 12 && bytes.HasPrefix(payload, []byte("Adobe")):
			adobeRGB = payload[11] == 0
		default:
		}
		return true
	}) && scans == 1 && (components == 1 || jfif || !rgbIDs && !adobeRGB)
}

func canvasJPEGPlaneBytes(w, h, hx, vy, blocks int) int64 {
	mx, my := 8*hx, 8*vy
	return int64((w+mx-1)/mx) * int64((h+my-1)/my) * int64(64*blocks)
}
