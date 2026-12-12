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

// LookupPickerCopyPNG serves bounded previews of owned Picker Copy PNGs.
// Other records and tiers have no access to its managed-file capability.
func (s *PreviewSession) LookupPickerCopyPNG(ctx context.Context, r PreviewRequest) (PreviewResult, bool, error) {
	return s.lookupPickerCopyPNG(ctx, r, (media.FFmpegProcessor{}).PreviewPNG)
}

func (s *PreviewSession) lookupPickerCopyPNG(ctx context.Context, r PreviewRequest, encode encodeScannedPNG) (result PreviewResult, handled bool, err error) {
	return s.lookupOwnedPNGCopy(ctx, r, false, encode)
}

// A drawer or Canvas thumbnail can also prove a PNG copied by native Paste.
// Clipboard provenance is not eligible for the picker-only 640 tier.
func (s *PreviewSession) lookupClipboardPosterPNG(ctx context.Context, r PreviewRequest) (PreviewResult, bool, error) {
	if r.Tier != 320 {
		return PreviewResult{}, false, nil
	}
	return s.lookupOwnedPNGCopy(ctx, r, true, (media.FFmpegProcessor{}).PreviewPNG)
}

func (s *PreviewSession) lookupOwnedPNGCopy(ctx context.Context, r PreviewRequest, clipboard bool, encode encodeScannedPNG) (result PreviewResult, handled bool, err error) {
	result = PreviewResult{ImageID: r.ImageID, Tier: r.Tier, IsVideo: r.IsVideo, RequestID: r.RequestID, Version: r.Version}
	if r.ImageID <= 0 || r.IsVideo || r.Tier != 320 && r.Tier != 640 {
		return result, false, nil
	}
	p := s.inner
	work, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(p.ctx, cancel)
	defer func() {
		if canceled := errors.Join(work.Err(), p.ctx.Err()); canceled != nil && handled {
			result.Outcome, result.Image, result.Revision = PreviewCanceled, nil, ""
			err = errors.Join(err, canceled)
		}
		stop()
		cancel()
	}()
	path, err := p.ownedPNGCopyPath(work, r.ImageID, clipboard)
	if err == sql.ErrNoRows || err == nil && !strings.EqualFold(filepath.Ext(path), ".png") {
		return result, false, nil
	}
	if err != nil {
		return pickerCopyLookupAdmissionFailure(result, err), true, err
	}

	// A normal hit already satisfies the established cache boundary. In
	// particular, native provenance must not disable ordinary warmed previews.
	// Clipboard posters always prove current bytes before using either a
	// warm cache or fresh encoding. Do not take the ordinary cache path.
	if !clipboard {
		ordinary, ordinaryErr := s.Lookup(work, r)
		if ordinary.Outcome != PreviewMiss &&
			!(ordinary.Outcome == PreviewFailed && !ordinary.CleanupFailed && errors.Is(ordinaryErr, errInvalidPreviewFile)) {
			return ordinary, true, ordinaryErr
		}
	}
	return p.lookupOwnedPNGCopy(work, r, result, clipboard, encode)
}

func (p *previewSession) ownedPNGCopyPath(ctx context.Context, id int64, clipboard bool) (path string, err error) {
	if err := p.admit(ctx); err != nil {
		return "", err
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	return p.ownedPNGCopyPathRow(ctx, id, clipboard)
}

func pickerCopyLookupAdmissionFailure(result PreviewResult, err error) PreviewResult {
	if err == errPreviewSessionBusy {
		result.Outcome = PreviewBusy
	}
	return result
}

func (p *previewSession) lookupOwnedPNGCopy(ctx context.Context, r PreviewRequest, result PreviewResult, clipboard bool, encode encodeScannedPNG) (PreviewResult, bool, error) {
	if err := p.admit(ctx); err != nil {
		return pickerCopyLookupAdmissionFailure(result, err), true, err
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	defer cancel()
	failure := func(err error) (PreviewResult, bool, error) {
		result, err = scannedPNGError(result, err)
		return result, true, err
	}
	before, err := p.proveOwnedPNGCopy(work, r.ImageID, false, clipboard)
	if err != nil {
		return failure(pickerCopySourceError(err))
	}
	snapshot, err := takePreviewSnapshotWithCheck(work, p.repo, p.root, r.ImageID, r.Tier, before.revision,
		func(ctx context.Context) (previewSnapshotRow, error) {
			current, err := p.proveExpectedOwnedPNGCopyLocked(ctx, r.ImageID, false, clipboard, nil)
			if err != nil {
				return previewSnapshotRow{}, pickerCopySourceError(err)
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
	captured, err := p.proveOwnedPNGCopy(work, r.ImageID, true, clipboard)
	if err != nil {
		return failure(pickerCopySourceError(err))
	}
	if !before.matches(captured) {
		return failure(errPreviewSnapshotStale)
	}
	image, err := encodeProvenPNG(work, captured.data, r.Tier, encode)
	captured.data = nil
	if err != nil {
		return failure(err)
	}
	after, err := p.proveOwnedPNGCopy(work, r.ImageID, false, clipboard)
	if err != nil {
		return failure(pickerCopySourceError(err))
	}
	if !captured.matches(after) {
		return failure(errPreviewSnapshotStale)
	}
	result.Outcome, result.Image, result.Revision = PreviewReady, image, after.revision
	return result, true, nil
}

// Expected source ineligibility is a preview miss. Cache errors are never
// passed here, so an invalid cache cannot be downgraded or trigger a retry.
func pickerCopySourceError(err error) error {
	if err == errInvalidPreviewFile || os.IsNotExist(err) {
		return errPreviewSnapshotStale
	}
	return err
}
