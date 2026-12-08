//go:build linux || windows

package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/media"
)

// LookupPickerCopyPNG is only for the selected Assets preview. Handled is
// false for records outside this capability; those use the normal lookup.
func (s *PreviewSession) LookupPickerCopyPNG(ctx context.Context, r PreviewRequest) (PreviewResult, bool, error) {
	return s.lookupPickerCopyPNG(ctx, r, (media.FFmpegProcessor{}).PreviewPNG)
}

func (s *PreviewSession) lookupPickerCopyPNG(ctx context.Context, r PreviewRequest, encode encodeScannedPNG) (result PreviewResult, handled bool, err error) {
	result = PreviewResult{ImageID: r.ImageID, Tier: r.Tier, IsVideo: r.IsVideo, RequestID: r.RequestID, Version: r.Version}
	if r.ImageID <= 0 || r.IsVideo || r.Tier != 640 {
		return result, false, nil
	}
	p := s.inner
	if err := p.admit(ctx); err != nil {
		if canceled := errors.Join(ctx.Err(), p.ctx.Err()); canceled != nil {
			result.Outcome = PreviewCanceled
			return result, true, errors.Join(err, canceled)
		}
		if err == errPreviewSessionBusy {
			result.Outcome = PreviewBusy
		}
		return result, true, err
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer func() {
		if canceled := errors.Join(work.Err(), p.ctx.Err()); canceled != nil && handled {
			result.Outcome, result.Image, result.Revision = PreviewCanceled, nil, ""
			err = errors.Join(err, canceled)
		}
		stop()
		cancel()
	}()
	var path string
	err = p.repo.DB.QueryRowContext(work, `SELECT i.file_path FROM images i
		JOIN import_file_ownership o ON o.image_id = i.id WHERE i.id = ? AND o.picker_copy = 1`, r.ImageID).Scan(&path)
	if err == sql.ErrNoRows || err == nil && !strings.EqualFold(filepath.Ext(path), ".png") {
		return result, false, nil
	}
	if err != nil {
		return result, true, err
	}
	failure := func(err error) (PreviewResult, bool, error) {
		if err == errInvalidPreviewFile || os.IsNotExist(err) {
			err = errPreviewSnapshotStale
		}
		result, err = scannedPNGError(result, err)
		return result, true, err
	}
	before, err := p.provePickerCopy(work, r.ImageID, false)
	if err != nil {
		return failure(err)
	}
	snapshot, err := takePreviewSnapshotWithCheck(work, p.repo, p.root, r.ImageID, r.Tier, before.revision,
		func(ctx context.Context) (previewSnapshotRow, error) {
			current, err := p.provePickerCopyLocked(ctx, r.ImageID, false)
			if err != nil {
				return previewSnapshotRow{}, err
			}
			if !before.matches(current) {
				return previewSnapshotRow{}, errPreviewSnapshotStale
			}
			return previewSnapshotRow{path: current.row.path, fingerprint: current.row.fingerprint, revision: current.row.revision}, nil
		})
	if err == nil {
		image, decodeErr := decodePreviewWebP(work, snapshot.bytes)
		if decodeErr == nil {
			decodeErr = snapshot.validate(work)
		}
		if closeErr := snapshot.Close(); closeErr != nil {
			result.CleanupFailed = true
			return result, true, errors.Join(decodeErr, closeErr)
		}
		if decodeErr != nil {
			return failure(decodeErr)
		}
		result.Outcome, result.Image, result.Revision = PreviewReady, image, before.revision
		return result, true, nil
	}
	// Only a proven cache-file miss may invoke the encoder.
	if _, missingCache := err.(*previewMissingPath); !missingCache {
		return failure(err)
	}
	select {
	case scannedPNGEncoder <- struct{}{}:
		defer func() { <-scannedPNGEncoder }()
	default:
		result.Outcome = PreviewBusy
		return result, true, errPreviewSessionBusy
	}
	captured, err := p.provePickerCopy(work, r.ImageID, true)
	if err != nil {
		return failure(err)
	}
	if !before.matches(captured) {
		return failure(errPreviewSnapshotStale)
	}
	image, err := encodeProvenPNG(work, captured.data, r.Tier, encode)
	captured.data = nil
	if err != nil {
		return failure(err)
	}
	after, err := p.provePickerCopy(work, r.ImageID, false)
	if err != nil {
		return failure(err)
	}
	if !captured.matches(after) {
		return failure(errPreviewSnapshotStale)
	}
	result.Outcome, result.Image, result.Revision = PreviewReady, image, after.revision
	return result, true, nil
}
