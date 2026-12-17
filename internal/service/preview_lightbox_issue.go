package service

import (
	"context"
	"database/sql"
	"errors"
	"os"
)

// LightboxOriginalIssue describes why an explicitly selected still did not
// display original pixels. It is independent of a successful rendition.
type LightboxOriginalIssue string

const (
	LightboxOriginalFormat       LightboxOriginalIssue = "format"
	LightboxOriginalByteLimit    LightboxOriginalIssue = "byte_limit"
	LightboxOriginalDecode       LightboxOriginalIssue = "decode"
	LightboxOriginalMemoryLimit  LightboxOriginalIssue = "decoded_memory_budget"
	LightboxOriginalColorProfile LightboxOriginalIssue = "icc_profile"
	LightboxOriginalAVIFLayout   LightboxOriginalIssue = "avif_original_layout"
	LightboxOriginalChanged      LightboxOriginalIssue = "source_unverified"
	LightboxOriginalMissing      LightboxOriginalIssue = "source_missing"
	LightboxOriginalPermission   LightboxOriginalIssue = "permission"
	LightboxOriginalDeadline     LightboxOriginalIssue = "deadline"
	LightboxOriginalRead         LightboxOriginalIssue = "read"
)

func (issue LightboxOriginalIssue) Error() string { return string(issue) }

func lightboxOriginalIssue(err error) LightboxOriginalIssue {
	var issue LightboxOriginalIssue
	switch {
	case errors.As(err, &issue):
		return issue
	case errors.Is(err, context.DeadlineExceeded):
		return LightboxOriginalDeadline
	case errors.Is(err, os.ErrPermission):
		return LightboxOriginalPermission
	case errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
		return LightboxOriginalMissing
	case errors.Is(err, errPreviewSnapshotStale), errors.Is(err, errPreviewSnapshotInvalid), errors.Is(err, errInvalidPreviewFile):
		return LightboxOriginalChanged
	default:
		return LightboxOriginalRead
	}
}

func (s *PreviewSession) finishLightboxOriginal(ctx context.Context, result *PreviewResult, err error) {
	// Only a service deadline means a failed action. Selection/window/cache
	// invalidation cancellation is expected and never gets a notice.
	if result.Outcome == PreviewCanceled && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && s.inner.ctx.Err() == nil {
		result.Outcome = PreviewFailed
	}
	if result.OriginalIssue == "" && (result.Outcome == PreviewFailed || result.Outcome == PreviewMiss) {
		result.OriginalIssue = lightboxOriginalIssue(err)
	}
}
