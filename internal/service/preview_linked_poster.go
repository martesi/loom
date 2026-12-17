package service

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"loom/internal/store"
)

// LookupPosterRendition uses the bounded native Copy/Paste capability for owned
// thumbnails. Other linked originals show only an existing catalogued cache
// entry; that fallback never follows the link or authorizes exporting bytes.
func (s *PreviewSession) LookupPosterRendition(ctx context.Context, r PreviewRequest) (PreviewResult, error) {
	return s.lookupPosterRendition(ctx, r, false)
}

// CanRetrySmallerPoster permits a lower-tier lookup only after a clean miss or
// confined-open refusal. An aggregate with additional errors (including
// cleanup failure) or an unrelated backend error must not authorize a retry.
func CanRetrySmallerPoster(result PreviewResult, err error) bool {
	if result.CleanupFailed || result.Image != nil {
		return false
	}
	if result.Outcome == PreviewMiss {
		return err == nil
	}
	if result.Outcome != PreviewFailed {
		return false
	}
	// errors.Join(refusal, nil) retains a wrapper even when all closes
	// succeeded. Never discard an additional error.
	for {
		joined, ok := err.(interface{ Unwrap() []error })
		if !ok {
			break
		}
		causes := joined.Unwrap()
		if len(causes) != 1 {
			return false
		}
		err = causes[0]
	}
	return err == errInvalidPreviewFile || err == syscall.ELOOP
}

func (s *PreviewSession) lookupPosterRendition(ctx context.Context, r PreviewRequest, linkedCanvas bool) (PreviewResult, error) {
	if !r.IsVideo && r.Tier == 320 {
		if pasted, handled, err := s.lookupClipboardPosterPNG(ctx, r); handled {
			return pasted, err
		}
	}
	result, err := s.LookupRendition(ctx, r)
	if result.CleanupFailed || result.Outcome == PreviewBusy || result.Outcome == PreviewCanceled {
		return result, err
	}
	if result.Outcome == PreviewReady && (!linkedCanvas || r.Tier == 320 || posterLongEdge(result) >= r.Tier) {
		return result, err
	}
	if !r.IsVideo && r.Tier == 320 && (result.Outcome == PreviewMiss || errors.Is(err, errInvalidPreviewFile)) {
		// Generic lookup refuses the managed two-link original. The Picker Copy
		// capability still has to prove that file and any warm cache itself.
		if owned, handled, ownedErr := s.LookupPickerCopyPNG(ctx, r); handled {
			return owned, ownedErr
		}
	}
	if result.Outcome != PreviewReady {
		poster, fallbackErr := s.lookupLinkedPoster(ctx, r, nil)
		if poster.Outcome == PreviewCanceled || poster.CleanupFailed {
			return poster, fallbackErr
		}
		if poster.Outcome == PreviewReady {
			result, err = poster, fallbackErr
		}
	}
	if !linkedCanvas || result.Outcome == PreviewReady && (r.Tier == 320 || posterLongEdge(result) >= r.Tier) {
		return result, err
	}
	rendition, handled, renditionErr := s.lookupLinkedCanvasStill(ctx, r, result)
	if rendition.Outcome == PreviewReady || rendition.Outcome == PreviewBusy || rendition.Outcome == PreviewCanceled || rendition.CleanupFailed ||
		handled && result.Outcome != PreviewReady {
		return rendition, renditionErr
	}
	// Keep the existing valid poster, but retain why the requested tier failed.
	if handled && rendition.Diagnostic.Present() {
		result.Diagnostic = rendition.Diagnostic
	}
	return result, err
}

func (s *PreviewSession) lookupLinkedPoster(ctx context.Context, r PreviewRequest, selected *previewSnapshotRow) (PreviewResult, error) {
	p := s.inner
	if err := p.admit(ctx); err != nil {
		return scannedPNGError(PreviewResult{
			ImageID: r.ImageID, Tier: r.Tier, IsVideo: r.IsVideo, RequestID: r.RequestID, Version: r.Version,
		}, err)
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	defer cancel()
	cacheRequest := r
	if selected != nil {
		cacheRequest.Tier = 320
	}
	img, token, outcome, cleanup, err := p.readLinkedPoster(work, cacheRequest, selected)
	if canceled := errors.Join(ctx.Err(), p.ctx.Err()); canceled != nil {
		img, token, outcome, err = nil, "", previewCanceled, errors.Join(err, canceled)
	}
	result, err := makePreviewResult(r, img, token, outcome, cleanup, err)
	result.ThumbnailOnly = selected != nil && result.Outcome == PreviewReady
	return result, err
}

func (p *previewSession) readLinkedPoster(ctx context.Context, r PreviewRequest, selected *previewSnapshotRow) (pixels image.Image, token string, outcome previewOutcome, cleanup bool, err error) {
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return nil, "", previewCanceled, false, err
		}
		return nil, "", previewBusy, false, errPreviewSnapshotBusy
	}
	expected, token, link, err := p.recordedLinkedPosterSource(ctx, r)
	unlock()
	if err != nil {
		return nil, "", snapshotOperationOutcome(err), false, err
	}
	if selected != nil && expected != *selected {
		return nil, "", previewMiss, false, errPreviewSnapshotStale
	}
	check := func(ctx context.Context) (previewSnapshotRow, error) {
		row, latest, current, err := p.recordedLinkedPosterSource(ctx, r)
		if err == nil && (row != expected || latest != token || !os.SameFile(link, current) ||
			link.Size() != current.Size() || !link.ModTime().Equal(current.ModTime())) {
			err = errPreviewSnapshotStale
		}
		return row, err
	}
	snapshot, err := takePreviewSnapshotWithCheck(ctx, p.repo, p.root, r.ImageID, r.Tier, token, check)
	if err != nil {
		return nil, "", snapshotOperationOutcome(err), false, err
	}
	defer func() {
		if closeErr := snapshot.Close(); closeErr != nil {
			pixels, token, outcome, cleanup, err = nil, "", previewFailed, true, errors.Join(err, closeErr)
		}
	}()
	pixels, err = decodePreviewWebP(ctx, snapshot.bytes)
	if err != nil {
		return nil, "", snapshotOperationOutcome(err), false, err
	}
	if err := snapshot.validate(ctx); err != nil {
		return nil, "", snapshotOperationOutcome(err), false, err
	}
	return pixels, token, previewReady, false, nil
}

func (p *previewSession) recordedLinkedPosterSource(ctx context.Context, r PreviewRequest) (row previewSnapshotRow, token string, link os.FileInfo, err error) {
	var marker string
	var size int64
	var trashed, undone bool
	err = p.repo.DB.QueryRowContext(ctx, `SELECT file_path, COALESCE(source_fingerprint, ''), source_revision,
		COALESCE(content_hash, ''), COALESCE(file_size, 0), trashed, import_undone FROM images WHERE id = ?`, r.ImageID).
		Scan(&row.path, &row.fingerprint, &row.revision, &marker, &size, &trashed, &undone)
	if err != nil {
		return row, "", nil, err
	}
	if trashed || undone || row.fingerprint == "" || row.revision <= 0 || size <= 0 ||
		!store.IsMediaFile(row.path) || store.IsVideoFile(row.path) != r.IsVideo || r.IsVideo && r.Tier != 320 {
		return row, "", nil, errPreviewSnapshotStale
	}
	nanos, ok := strings.CutPrefix(marker, "stat:"+strconv.FormatInt(size, 10)+":")
	modTime, parseErr := strconv.ParseInt(nanos, 10, 64)
	relative, relErr := filepath.Rel(p.root.path, row.path)
	if !ok || parseErr != nil || relErr != nil || !filepath.IsLocal(relative) || relative == "." {
		return row, "", nil, errPreviewSnapshotStale
	}
	first, _, _ := strings.Cut(relative, string(filepath.Separator))
	if strings.EqualFold(first, ".loom") {
		return row, "", nil, errPreviewSnapshotStale
	}
	// Lstat under the opened repository checks the link itself. It does
	// not resolve an outside destination or open any source bytes.
	link, err = p.root.root.Lstat(relative)
	if err != nil {
		return row, "", nil, markPreviewMissingPath(err)
	}
	if link.Mode()&os.ModeSymlink == 0 {
		return row, "", nil, errPreviewSnapshotStale
	}
	return row, previewRevision(row.path, size, time.Unix(0, modTime), row.revision), link, nil
}
