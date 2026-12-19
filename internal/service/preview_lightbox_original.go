package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io"
	"path/filepath"
	"strings"

	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
	"golang.org/x/image/webp"

	"loom/internal/media"
)

// A selected full-frame decode can hold the detached input, a codec copy,
// working planes and the RGBA upload together. Budget those allocations, not
// an image's shape or the smaller file limit used by background PNG previews.
const (
	lightboxOriginalWorkingBytes = 384 << 20
	lightboxOriginalInputBudget  = lightboxOriginalWorkingBytes / 3
)

var lightboxOriginalWork = make(chan struct{}, 1)

func lightboxOriginalPixelBudget(data []byte) int {
	// The largest decoder working set here is a full frame with component
	// and conversion buffers. Count compressed bytes twice for decoder copies.
	return max(0, lightboxOriginalWorkingBytes-2*len(data)) / 16
}

// Only the selected still uses original pixels. Keep the detached input
// bytes bounded separately from the decoded pixels.
func (p *previewSession) lightboxOriginal(ctx context.Context, r PreviewRequest, row previewSnapshotRow, token string, generation uint64, decoder OriginalJPEGDecoder) (image.Image, *PreviewAnimation, error) {
	ext := strings.ToLower(filepath.Ext(row.path))
	if r.IsVideo {
		return nil, nil, nil
	}
	if !lightboxStillExtension(ext) {
		return nil, nil, LightboxOriginalFormat
	}
	rel, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.EqualFold(first, ".loom") {
		return nil, nil, errPreviewSnapshotInvalid
	}
	info, err := p.root.sourceSnapshot(row.path)
	if err != nil {
		return nil, nil, markPreviewMissingPath(err)
	}
	if ext == ".png" {
		pixels, err := p.streamLightboxStill(ctx, r, rel, row, token, generation, info, decodeStreamedLightboxPNG)
		return pixels, nil, err
	}
	if info.Size() > lightboxOriginalInputBudget && (ext == ".jpg" || ext == ".jpeg") {
		pixels, err := p.streamLightboxStill(ctx, r, rel, row, token, generation, info, decodeStreamedLightboxJPEG)
		return pixels, nil, err
	}
	if info.Size() > lightboxOriginalInputBudget {
		return nil, nil, LightboxOriginalByteLimit
	}
	if info.Size() <= 0 {
		return nil, nil, LightboxOriginalDecode
	}
	data, before, err := p.readRenditionSourceWithin(ctx, rel, row, token, nil, lightboxOriginalInputBudget)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var pixels image.Image
	var animation *PreviewAnimation
	if cached := p.lightboxOriginals.reuse(generation, false); cached != nil {
		pixels = cached
	} else {
		pixels, animation = decodeSelectedLightboxOriginal(ctx, data, ext, decoder)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if pixels == nil {
		failure := selectedOriginalDecodeFailure(row.path, data)
		if (ext == ".jpg" || ext == ".jpeg") && errors.Is(failure, LightboxOriginalMemoryLimit) {
			detail := previewOriginalFailureDetail(LightboxOriginalMemoryLimit, failure, row.path)
			if jpegFrameWithinSelectedBudget(detail.width, detail.height, lightboxStreamedPixelLimit) {
				// Charging the compressed bytes must not reject an image that fits
				// the same streaming decoder used for larger JPEG files.
				pixels, err := p.streamLightboxStill(ctx, r, rel, row, token, generation, before, decodeStreamedLightboxJPEG)
				return pixels, nil, err
			}
		}
		return nil, nil, failure
	}
	var reusable *image.RGBA
	if animation == nil {
		reusable = lightboxReopenRGBA(pixels)
		if reusable != nil {
			pixels = reusable
		}
	}
	after, current, err := p.resolveRendition(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	if after != row || current != token {
		return nil, nil, errPreviewSnapshotStale
	}
	if _, _, err := p.readRenditionSourceWithin(ctx, rel, row, token, before, lightboxOriginalInputBudget); err != nil {
		return nil, nil, err
	}
	if ctx.Err() == nil {
		p.lightboxOriginals.remember(generation, false, reusable)
	}
	return pixels, animation, ctx.Err()
}

func lightboxStillExtension(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif":
		return true
	default:
		return false
	}
}

func decodeSelectedLightboxOriginal(ctx context.Context, data []byte, ext string, nativeJPEG OriginalJPEGDecoder) (pixels image.Image, animation *PreviewAnimation) {
	if len(data) > lightboxOriginalInputBudget || ctx.Err() != nil {
		return nil, nil
	}
	pixelLimit := lightboxOriginalPixelBudget(data)
	switch ext {
	case ".avif":
		pixels = media.DecodeSelectedAVIFStill(data, pixelLimit)
	case ".jpg", ".jpeg":
		if nativeJPEG != nil {
			pixels = tryLargeLightboxJPEG(ctx, data, nativeJPEG)
		}
		if pixels == nil && ctx.Err() == nil {
			if decoded := decodeOrientedJPEGWithin(data, pixelLimit, true); decoded != nil {
				pixels = rgbaLightboxJPEG(decoded)
			}
		}
	case ".webp":
		pixels = decodeLightboxWebP(data, pixelLimit, true)
	case ".gif":
		animation = decodeLightboxGIF(ctx, data)
		if animation != nil {
			pixels = animation.Frames[0].Image
			if len(animation.Frames) == 1 {
				animation = nil // Static GIFs need no animation timer.
			}
		}
	case ".png":
		if decoded := decodeLightboxPNGWithin(data, pixelLimit, pixelLimit, true); decoded != nil {
			pixels = decoded
		}
	default:
		pixels = decodeLightboxStill(data, ext)
	}
	return pixels, animation
}

func decodeLightboxStill(data []byte, ext string) image.Image {
	switch ext {
	case ".png":
		if pixels := decodeLightboxPNG(data); pixels != nil {
			return pixels
		}
	case ".jpg", ".jpeg":
		return decodeLightboxJPEG(data)
	case ".avif":
		return media.DecodeAVIFStill(data)
	case ".webp":
		return decodeLightboxWebP(data, min(maxPreviewPixels, maxPreviewDecodedBytes/4), false)
	}
	return nil
}

func decodeLightboxWebP(data []byte, pixelLimit int, selected bool) image.Image {
	hasEXIF := len(data) > 20 && string(data[12:16]) == "VP8X" && data[20]&0x08 != 0
	cfg, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		(!selected && (cfg.Width > maxPreviewAxis || cfg.Height > maxPreviewAxis)) || cfg.Width > pixelLimit/cfg.Height {
		return nil
	}
	if hasEXIF && (!selected || data[20]&(0x20|0x02) != 0 || !webpHasIdentityEXIF(data)) {
		return nil // Nontrivial orientation, ICC and animation stay with the rendition renderer.
	}
	if (hasEXIF || cfg.Width > maxPreviewPixels/cfg.Height) && !validLargeWebPFrame(data, cfg) {
		return nil
	}
	pixels, err := webp.Decode(bytes.NewReader(data))
	if err != nil || pixels == nil || pixels.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) {
		return nil
	}
	return pixels
}

// Only TIFF orientation affects how these original pixels should be shown.
func webpHasIdentityEXIF(data []byte) bool {
	src := bytes.NewReader(data)
	form, chunks, err := riff.NewReader(src)
	if err != nil || form != (riff.FourCC{'W', 'E', 'B', 'P'}) {
		return false
	}
	found := false
	for {
		id, length, _, err := chunks.Next()
		if err != nil {
			return err == io.EOF && found
		}
		if uint64(length) > uint64(src.Len()) {
			return false
		}
		switch id {
		case riff.FourCC{'I', 'C', 'C', 'P'}, riff.FourCC{'A', 'N', 'I', 'M'}, riff.FourCC{'A', 'N', 'M', 'F'}:
			return false
		case riff.FourCC{'E', 'X', 'I', 'F'}:
			start := len(data) - src.Len()
			if found || !media.EXIFOrientationIsIdentity(data[start:start+int(length)]) {
				return false
			}
			found = true
		}
	}
}

// The extended WebP config describes the canvas, not the frame allocation.
// Check both before admitting an EXIF source or the larger selected budget.
func validLargeWebPFrame(data []byte, canvas image.Config) bool {
	form, chunks, err := riff.NewReader(bytes.NewReader(data))
	if err != nil || form != (riff.FourCC{'W', 'E', 'B', 'P'}) {
		return false
	}
	for {
		id, length, chunk, err := chunks.Next()
		if err != nil {
			return false
		}
		switch id {
		case riff.FourCC{'V', 'P', '8', 'X'}:
			var flags [1]byte
			if length != 10 {
				return false
			}
			if _, err := io.ReadFull(chunk, flags[:]); err != nil || flags[0]&(0x20|0x02) != 0 {
				return false // Keep profile and animation handling in the rendition route.
			}
		case riff.FourCC{'V', 'P', '8', ' '}:
			if length > uint32(len(data)) {
				return false
			}
			d := vp8.NewDecoder()
			d.Init(chunk, int(length))
			frame, err := d.DecodeFrameHeader()
			return err == nil && frame.Width == canvas.Width && frame.Height == canvas.Height
		case riff.FourCC{'V', 'P', '8', 'L'}:
			frame, err := vp8l.DecodeConfig(chunk)
			return err == nil && frame.Width == canvas.Width && frame.Height == canvas.Height
		}
	}
}

func decodeLightboxPNG(data []byte) *image.RGBA {
	return decodeLightboxPNGWithinBudget(data, min(maxPreviewPixels, maxPreviewDecodedBytes/4), 0)
}

func decodeLightboxPNGWithinBudget(data []byte, pixelLimit, highDepthPixelLimit int) *image.RGBA {
	return decodeLightboxPNGWithin(data, pixelLimit, highDepthPixelLimit, false)
}

func decodeLightboxPNGWithin(data []byte, pixelLimit, highDepthPixelLimit int, selected bool) *image.RGBA {
	byteLimit := scannedPNGByteLimit
	if selected {
		byteLimit = lightboxOriginalInputBudget
	}
	if !admitPNGChunksWithin(data, true, byteLimit) {
		return nil
	}
	// The validated IHDR stores bit depth after its eight dimension bytes.
	if data[24] > 8 {
		pixelLimit = highDepthPixelLimit
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	width, height := config.Width, config.Height
	if err != nil || width <= 0 || height <= 0 || (!selected && (width > maxPreviewAxis || height > maxPreviewAxis)) ||
		width > pixelLimit/height {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	bounds := image.Rect(0, 0, config.Width, config.Height)
	if err != nil || img.Bounds() != bounds {
		return nil
	}
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, bounds, img, image.Point{}, draw.Src)
	return rgba
}
