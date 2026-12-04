package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"

	"golang.org/x/image/webp"
)

const (
	maxPreviewAxis         = 4096
	maxPreviewPixels       = 8 << 20
	maxPreviewDecodedBytes = 32 << 20
)

var errInvalidPreviewImage = errors.New("invalid preview image")

// These limits bound the nominal four-byte pixel buffer, not all temporary
// allocations made by the decoder. Callers must also bound concurrency and
// retained images. Decode itself cannot be interrupted by context cancellation.
func decodePreviewWebP(ctx context.Context, data []byte) (image.Image, error) {
	return decodePreviewWebPWith(ctx, data, webp.Decode)
}

func decodePreviewWebPWith(ctx context.Context, data []byte, decode func(io.Reader) (image.Image, error)) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) == 0 || int64(len(data)) > maxConfinedPreviewBytes {
		return nil, errInvalidPreviewImage
	}
	config, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errInvalidPreviewImage
	}
	if !validPreviewDimensions(config.Width, config.Height) {
		return nil, errInvalidPreviewImage
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	decoded, err := decode(bytes.NewReader(data))
	if cancelErr := ctx.Err(); cancelErr != nil {
		return nil, cancelErr
	}
	if err != nil || decoded == nil || decoded.Bounds() != image.Rect(0, 0, config.Width, config.Height) {
		return nil, errInvalidPreviewImage
	}
	return decoded, nil
}

func validPreviewDimensions(width, height int) bool {
	if width <= 0 || height <= 0 || width > maxPreviewAxis || height > maxPreviewAxis {
		return false
	}
	return width <= maxPreviewPixels/height && width <= (maxPreviewDecodedBytes/4)/height
}
