package service

import (
	"bytes"
	"context"
	"image"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"

	"golang.org/x/image/webp"
)

// Only the selected still uses original pixels. The byte limit bounds the
// detached source; validPreviewDimensions bounds each decoded 8-bit pixel
// buffer to 32 MiB for PNG/WebP; JPEGs use their separate selected budget.
func (p *previewSession) lightboxOriginal(ctx context.Context, r PreviewRequest, row previewSnapshotRow, token string) (image.Image, error) {
	ext := strings.ToLower(filepath.Ext(row.path))
	if r.IsVideo || ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
		return nil, nil
	}
	rel, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	if err != nil || !filepath.IsLocal(rel) || rel == "." || strings.EqualFold(first, ".loom") {
		return nil, errPreviewSnapshotInvalid
	}
	info, err := p.root.sourceSnapshot(row.path)
	if err != nil {
		return nil, markPreviewMissingPath(err)
	}
	if info.Size() <= 0 || info.Size() > scannedPNGByteLimit {
		return nil, nil
	}
	data, before, err := p.readSmallRenditionSource(rel, row, token, nil)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pixels := decodeLightboxStill(data, ext)
	if err := ctx.Err(); err != nil || pixels == nil {
		return nil, err
	}
	after, current, err := p.resolveRendition(ctx, r)
	if err != nil {
		return nil, err
	}
	if after != row || current != token {
		return nil, errPreviewSnapshotStale
	}
	if _, _, err := p.readSmallRenditionSource(rel, row, token, before); err != nil {
		return nil, err
	}
	return pixels, ctx.Err()
}

func decodeLightboxStill(data []byte, ext string) image.Image {
	switch ext {
	case ".png":
		if pixels := decodeLightboxPNG(data); pixels != nil {
			return pixels
		}
	case ".jpg", ".jpeg":
		return decodeLightboxJPEG(data)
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
	// IHDR bit depth follows its eight dimension bytes. Exclude 16-bit
	// pixels so the decoder and premultiplied bitmap each fit the 8-bit budget.
	if !admitScannedPNGChunks(data) || data[24] > 8 {
		return nil
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validPreviewDimensions(config.Width, config.Height) {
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
