package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"

	"golang.org/x/image/webp"

	"loom/internal/media"
)

// The selected PNG and JPEG paths can hold one 8-bit decoded image and
// one premultiplied RGBA copy, together bounded to 96 MiB. Background
// PNG previews keep the smaller budget, and all paths keep the axis limit.
const lightboxSelectedStillPixelLimit = (96 << 20) / 8

// Only the selected still uses original pixels. Keep the detached input
// bytes bounded separately from the decoded pixels.
func (p *previewSession) lightboxOriginal(ctx context.Context, r PreviewRequest, row previewSnapshotRow, token string) (image.Image, *PreviewAnimation, LightboxOriginalReason, error) {
	ext := strings.ToLower(filepath.Ext(row.path))
	if r.IsVideo {
		return nil, nil, "", nil
	}
	if !lightboxStillExtension(ext) {
		return nil, nil, LightboxOriginalCodec, nil
	}
	rel, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.EqualFold(first, ".loom") {
		return nil, nil, LightboxOriginalUnverified, errPreviewSnapshotInvalid
	}
	info, err := p.root.sourceSnapshot(row.path)
	if err != nil {
		return nil, nil, LightboxOriginalUnverified, markPreviewMissingPath(err)
	}
	if info.Size() <= 0 {
		return nil, nil, LightboxOriginalUnverified, errInvalidPreviewFile
	}
	if info.Size() > scannedPNGByteLimit {
		return nil, nil, LightboxOriginalSize, nil
	}
	data, before, err := p.readSmallRenditionSource(rel, row, token, nil)
	if err != nil {
		return nil, nil, originalSourceReason(err), err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, originalSourceReason(err), err
	}
	pixels, animation := decodeLightboxOriginal(ctx, data, ext)
	if err := ctx.Err(); err != nil {
		return nil, nil, "", err
	}
	if pixels == nil {
		return nil, nil, LightboxOriginalCodec, nil
	}
	after, current, err := p.resolveRendition(ctx, r)
	if err != nil {
		return nil, nil, originalSourceReason(err), err
	}
	if after != row || current != token {
		return nil, nil, LightboxOriginalStale, errPreviewSnapshotStale
	}
	if _, _, err := p.readSmallRenditionSource(rel, row, token, before); err != nil {
		return nil, nil, originalSourceReason(err), err
	}
	return pixels, animation, "", ctx.Err()
}

func originalSourceReason(err error) LightboxOriginalReason {
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, errPreviewSnapshotBusy):
		return ""
	case errors.Is(err, errPreviewSnapshotStale):
		return LightboxOriginalStale
	default:
		return LightboxOriginalUnverified
	}
}

func lightboxStillExtension(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif":
		return true
	default:
		return false
	}
}

func decodeLightboxOriginal(ctx context.Context, data []byte, ext string) (image.Image, *PreviewAnimation) {
	var pixels image.Image
	var animation *PreviewAnimation
	switch ext {
	case ".gif":
		animation = decodeLightboxGIF(ctx, data)
		if animation != nil {
			pixels = animation.Frames[0].Image
		}
	case ".png":
		if decoded := decodeLightboxPNGWithinBudget(data, lightboxSelectedStillPixelLimit); decoded != nil {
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
		if len(data) > 20 && string(data[12:16]) == "VP8X" && data[20]&0x08 != 0 {
			return nil // Leave EXIF handling to the renderer.
		}
		config, err := webp.DecodeConfig(bytes.NewReader(data))
		if err != nil || !validPreviewDimensions(config.Width, config.Height) {
			return nil
		}
		pixels, err := webp.Decode(bytes.NewReader(data))
		if err == nil && pixels != nil && pixels.Bounds() == image.Rect(0, 0, config.Width, config.Height) {
			return pixels
		}
	}
	return nil
}

func decodeLightboxPNG(data []byte) *image.RGBA {
	return decodeLightboxPNGWithinBudget(data, min(maxPreviewPixels, maxPreviewDecodedBytes/4))
}

func decodeLightboxPNGWithinBudget(data []byte, pixelLimit int) *image.RGBA {
	// IHDR bit depth follows its eight dimension bytes. Exclude 16-bit
	// pixels so the decoder and premultiplied bitmap each fit the 8-bit budget.
	if !admitScannedPNGChunks(data) || data[24] > 8 {
		return nil
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	width, height := config.Width, config.Height
	if err != nil || width <= 0 || height <= 0 || width > maxPreviewAxis || height > maxPreviewAxis ||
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
