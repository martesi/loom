package service

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"path/filepath"
	"strings"

	"golang.org/x/image/webp"
)

// A cold still can use original pixels if both encoded and decoded sizes
// fit the Lightbox budget. Otherwise the caller renders the ordinary tier.
func (p *previewSession) smallLightboxOriginal(ctx context.Context, r PreviewRequest, row previewSnapshotRow, token string) (image.Image, error) {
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
	if ext == ".png" {
		if png := decodeLightboxPNG(data); png != nil {
			return png
		}
		return nil
	}
	reader := bytes.NewReader(data)
	decodeConfig, decode := jpeg.DecodeConfig, jpeg.Decode
	if ext == ".webp" {
		decodeConfig, decode = webp.DecodeConfig, webp.Decode
	}
	config, err := decodeConfig(reader)
	if err != nil || !validPreviewDimensions(config.Width, config.Height) ||
		config.Width > (maxPreviewDecodedBytes/8)/config.Height {
		return nil
	}
	reader.Reset(data)
	pixels, err := decode(reader)
	if err != nil || pixels == nil || pixels.Bounds() != image.Rect(0, 0, config.Width, config.Height) {
		return nil
	}
	return pixels
}
