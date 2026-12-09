//go:build linux || windows

package service

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"path/filepath"
	"strings"
)

// LookupLightboxPickerPNG reads only an unchanged, owned Picker Copy PNG.
// An ineligible source leaves the normal cached preview path available.
func (s *PreviewSession) LookupLightboxPickerPNG(ctx context.Context, r PreviewRequest, path string, revision int64, fingerprint string) (PreviewResult, bool, error) {
	result := PreviewResult{ImageID: r.ImageID, Tier: r.Tier, RequestID: r.RequestID, Version: r.Version}
	if r.ImageID <= 0 || r.IsVideo || revision <= 0 || fingerprint == "" || !strings.EqualFold(filepath.Ext(path), ".png") {
		return result, false, nil
	}
	failure := func(err error) (PreviewResult, bool, error) {
		failed, err := scannedPNGError(result, err)
		return failed, true, err
	}
	p := s.inner
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer cancel()
	defer stop()
	if err := p.admit(work); err != nil {
		if err == errPreviewSessionBusy {
			result.Outcome = PreviewBusy
			return result, true, err
		}
		return failure(err)
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()

	currentPath, err := p.pickerCopyPathRow(work, r.ImageID)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, nil
	}
	if err != nil {
		return failure(err)
	}
	if currentPath != path {
		return failure(errPreviewSnapshotStale)
	}
	unlock, ok := tryPreviewReadLocks(work, p.repo.Path, r.ImageID)
	if !ok {
		err := work.Err()
		if err == nil {
			err = errPreviewSnapshotBusy
		}
		return failure(err)
	}
	defer unlock()

	row, err := p.pickerCopyRow(work, r.ImageID)
	if err == nil && (row.path != path || row.revision != revision || row.fingerprint != fingerprint) {
		err = errPreviewSnapshotStale
	}
	if err != nil {
		return failure(err)
	}
	before, err := p.proveExpectedPickerCopyLocked(work, r.ImageID, true, &row)
	if errors.Is(err, errPreviewSnapshotInvalid) {
		return result, false, nil
	}
	if err != nil {
		return failure(pickerCopySourceError(err))
	}
	img := decodeLightboxPNG(before.data)
	before.data = nil
	if err := work.Err(); err != nil {
		return failure(err)
	}
	if img == nil {
		return result, false, nil
	}
	after, err := p.proveExpectedPickerCopyLocked(work, r.ImageID, false, &row)
	if err == nil && !before.matches(after) {
		err = errPreviewSnapshotStale
	}
	if err == nil {
		err = work.Err()
	}
	if err == nil {
		err = p.ctx.Err()
	}
	if err != nil {
		return failure(pickerCopySourceError(err))
	}
	result.Image, result.Revision, result.Outcome = img, after.revision, PreviewReady
	return result, true, nil
}

func decodeLightboxPNG(data []byte) *image.RGBA {
	// IHDR bit depth follows its eight dimension bytes. Exclude 16-bit
	// pixels; budget both the decoded pixels and the premultiplied bitmap.
	if !admitScannedPNGChunks(data) || data[24] > 8 {
		return nil
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validPreviewDimensions(config.Width, config.Height) ||
		config.Width > (maxPreviewDecodedBytes/8)/config.Height {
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
