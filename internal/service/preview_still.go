package service

import (
	"context"
	"image"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"strings"

	vpxwebp "github.com/gen2brain/vpx/webp"
	xdraw "golang.org/x/image/draw"
)

// decodeStagedStillPreview only accepts a verified detached source. A nil
// image keeps the existing FFmpeg path for unsupported or larger inputs.
func decodeStagedStillPreview(ctx context.Context, src string, maxWidth int) (image.Image, error) {
	if maxWidth <= 0 || maxWidth > 2048 {
		return nil, errInvalidPreviewImage
	}
	ext := strings.ToLower(filepath.Ext(src))
	if !nativeStillRenditionFormat(ext) {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, joinRenditionErrors(err, f.Close())
	}
	if info.Size() <= 0 || info.Size() > scannedPNGByteLimit {
		return nil, f.Close()
	}
	data, readErr := readPreviewBytes(renditionSourceReader{ctx, f}, info.Size(), scannedPNGByteLimit)
	if err := joinRenditionErrors(readErr, f.Close()); err != nil {
		return nil, err
	}
	return decodeNativeStillRendition(ctx, data, ext, maxWidth)
}

func nativeStillRenditionFormat(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".avif":
		return true
	}
	return false
}

// The caller supplies detached bytes already checked against its source and
// encoded-byte budget, and a validated rendition width.
func decodeNativeStillRendition(ctx context.Context, data []byte, ext string, maxWidth int) (image.Image, error) {
	if ext == ".webp" && len(data) > 20 && string(data[12:16]) == "VP8X" &&
		data[20]&(0x20|0x08|0x02) != 0 {
		return nil, nil // Preserve ICC, EXIF and animation handling in FFmpeg.
	}
	var pixels image.Image
	if ext == ".jpg" || ext == ".jpeg" {
		// A separate profile may need the legacy renderer's color handling.
		if !unprofiledJPEG(data) {
			return nil, nil
		}
		pixels = decodeOrientedJPEG(data)
	} else {
		pixels = decodeLightboxStill(data, ext)
	}
	if pixels == nil || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	size := pixels.Bounds().Size()
	width := min(size.X, maxWidth)
	height := max(1, (size.Y*width+size.X/2)/size.X)
	bounds := image.Rect(0, 0, width, height)
	if pixels.Bounds() != bounds {
		resized := image.NewRGBA(bounds)
		xdraw.CatmullRom.Scale(resized, bounds, pixels, pixels.Bounds(), draw.Src, nil)
		pixels = resized
	}
	return pixels, ctx.Err()
}

// encodeStillPreviewWebP writes the same on-disk format as the Wails cache.
// Use one worker; the preview admission limit owns parallelism across images.
func encodeStillPreviewWebP(ctx context.Context, dst io.Writer, pixels image.Image) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if pixels == nil {
		return errInvalidPreviewImage
	}
	size := pixels.Bounds().Size()
	if !validPreviewDimensions(size.X, size.Y) {
		return errInvalidPreviewImage
	}
	if err := vpxwebp.Encode(dst, pixels, vpxwebp.EncodeOptions{Quality: 70, Method: 4, Threads: 1}); err != nil {
		return err
	}
	return ctx.Err()
}
