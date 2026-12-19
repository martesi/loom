package service

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"

	"loom/internal/media"
)

// Decode a private, verified copy so readers never race a mutable original.
// The copy is on disk, not a compressed-file-sized allocation in RAM.
func (p *previewSession) streamLightboxStill(ctx context.Context, r PreviewRequest, relative string, row previewSnapshotRow, token string, generation uint64, expected os.FileInfo, decode func(context.Context, io.ReadSeeker) (image.Image, error)) (image.Image, error) {
	if expected.Size() <= 0 {
		return nil, LightboxOriginalDecode
	}
	var pixels image.Image
	if cached := p.lightboxOriginals.reuse(generation, false); cached != nil {
		pixels = cached
	} else {
		var err error
		pixels, err = p.decodeVerifiedLightboxStill(ctx, relative, row, expected, decode)
		if err != nil {
			return nil, err
		}
	}
	after, current, err := p.resolveRendition(ctx, r)
	if err != nil {
		return nil, err
	}
	if after != row || current != token {
		return nil, errPreviewSnapshotStale
	}
	if err := p.copyLightboxSource(ctx, io.Discard, relative, row, expected); err != nil {
		return nil, err
	}
	named, err := openRenditionSource(p.root, relative)
	if err != nil {
		return nil, markPreviewMissingPath(err)
	}
	info, statErr := named.Stat()
	if err := joinRenditionErrors(statErr, named.Close()); err != nil {
		return nil, err
	}
	if !samePreviewFileVersion(expected, info) {
		return nil, errPreviewSnapshotStale
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.lightboxOriginals.remember(generation, false, lightboxReopenRGBA(pixels))
	return pixels, nil
}

func (p *previewSession) decodeVerifiedLightboxStill(ctx context.Context, relative string, row previewSnapshotRow, expected os.FileInfo, decode func(context.Context, io.ReadSeeker) (image.Image, error)) (pixels image.Image, err error) {
	staged, err := os.CreateTemp("", "loom-lightbox-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if cleanup := errors.Join(staged.Close(), os.Remove(staged.Name())); cleanup != nil {
			pixels, err = nil, joinRenditionErrors(err, cleanup)
		}
	}()
	if err := p.copyLightboxSource(ctx, staged, relative, row, expected); err != nil {
		return nil, err
	}
	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return decode(ctx, staged)
}

const lightboxStreamedPixelLimit = lightboxOriginalWorkingBytes / 16

func streamedOriginalMemoryLimit(codec string, cfg image.Config) error {
	d := PreviewDiagnostic{stage: "original_decode", decoder: codec, cause: string(LightboxOriginalMemoryLimit), width: cfg.Width, height: cfg.Height, pixelLimit: lightboxStreamedPixelLimit}
	return errors.Join(LightboxOriginalMemoryLimit, previewOriginalDecodeError{d})
}

func (p *previewSession) copyLightboxSource(ctx context.Context, dst io.Writer, relative string, row previewSnapshotRow, expected os.FileInfo) error {
	source, err := openRenditionSource(p.root, relative)
	if err != nil {
		return markPreviewMissingPath(err)
	}
	return joinRenditionErrors(copyVerifiedRenditionSource(ctx, dst, source, expected, row.fingerprint), source.Close())
}

func decodeStreamedLightboxPNG(ctx context.Context, file io.ReadSeeker) (image.Image, error) {
	reader := renditionSourceReader{ctx, file}
	rewind := func() error {
		_, err := file.Seek(0, io.SeekStart)
		return err
	}
	if err := rewind(); err != nil {
		return nil, err
	}
	cfg, err := png.DecodeConfig(reader)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if cfg.Width > lightboxStreamedPixelLimit/cfg.Height {
		return nil, streamedOriginalMemoryLimit("png", cfg)
	}
	if err := rewind(); err != nil {
		return nil, err
	}
	if !admitPNGChunkStream(reader, true) {
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if err := rewind(); err != nil {
		return nil, err
	}
	img, err := png.Decode(reader)
	bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
	if err != nil || img.Bounds() != bounds {
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba, nil
	}
	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, bounds, img, image.Point{}, draw.Src)
	return rgba, ctx.Err()
}

func decodeStreamedLightboxJPEG(ctx context.Context, file io.ReadSeeker) (image.Image, error) {
	reader := renditionSourceReader{ctx, file}
	cfg, err := jpeg.DecodeConfig(reader)
	if err != nil {
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if !jpegFrameWithinSelectedBudget(cfg.Width, cfg.Height, lightboxStreamedPixelLimit) {
		return nil, streamedOriginalMemoryLimit("jpeg", cfg)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	orientation, err := media.JPEGOrientation(reader)
	if err != nil {
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if ok, profile := streamedJPEGColor(reader); !ok {
		if profile {
			return nil, LightboxOriginalColorProfile
		}
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	pixels, err := jpeg.Decode(reader)
	if err != nil || pixels.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) {
		return nil, errors.Join(LightboxOriginalDecode, ctx.Err())
	}
	if orientation != 1 {
		pixels = orientedJPEG{pixels, orientation}
	}
	return rgbaLightboxJPEG(pixels), ctx.Err()
}

// Match the selected portable JPEG ICC check without retaining whole segments
// (except an individual APP2 segment, which JPEG limits to less than 64 KiB).
func streamedJPEGColor(reader io.Reader) (ok, rejectedProfile bool) {
	src := bufio.NewReader(reader)
	var prefix [2]byte
	if _, err := io.ReadFull(src, prefix[:]); err != nil || prefix != [2]byte{0xff, 0xd8} {
		return false, false
	}
	var payload [65533]byte
	seenProfile := false
	for {
		if _, err := src.ReadSlice(0xff); err == bufio.ErrBufferFull {
			continue
		} else if err != nil {
			return false, false
		}
		marker, err := src.ReadByte()
		for marker == 0xff && err == nil {
			marker, err = src.ReadByte()
		}
		if err != nil {
			return false, false
		}
		switch {
		case marker == 0xd9:
			return true, false
		case marker == 0x00 || marker == 0x01 || marker >= 0xd0 && marker <= 0xd7:
			continue
		}
		if _, err := io.ReadFull(src, prefix[:]); err != nil {
			return false, false
		}
		size := int(binary.BigEndian.Uint16(prefix[:])) - 2
		if size < 0 {
			return false, false
		}
		if marker != 0xe2 {
			if _, err := src.Discard(size); err != nil {
				return false, false
			}
			continue
		}
		part := payload[:size]
		if _, err := io.ReadFull(src, part); err != nil {
			return false, false
		}
		if isJPEGICC(marker, part) {
			if seenProfile || len(part) < 14 || part[12] != 1 || part[13] != 1 || !knownSRGBColorProfile(part[14:]) {
				return false, true
			}
			seenProfile = true
		}
	}
}
