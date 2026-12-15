package service

import (
	"context"
	"errors"
	"image"
)

// PreviewOutcome is authoritative; do not infer it from the diagnostic error.
type PreviewOutcome uint8

const (
	PreviewFailed PreviewOutcome = iota
	PreviewReady
	PreviewMiss
	PreviewBusy
	PreviewCanceled
)

// PreviewRequest carries caller-owned identity. RequestID and Version are
// echoed in the result; the service does not validate either value.
type PreviewRequest struct {
	ImageID   int64
	Tier      int
	IsVideo   bool
	RequestID uint64
	Version   uint64
}

// LightboxOriginalReason describes a selected still falling back from its
// original. Values contain no filenames or other source data.
type LightboxOriginalReason string

const (
	LightboxOriginalUnverified LightboxOriginalReason = "source-unverified"
	LightboxOriginalStale      LightboxOriginalReason = "catalog-changed"
	LightboxOriginalSize       LightboxOriginalReason = "byte-limit"
	LightboxOriginalCodec      LightboxOriginalReason = "decode-unsupported"
	LightboxOriginalLink       LightboxOriginalReason = "linked-access-unapproved"
)

type PreviewResult struct {
	ImageID        int64
	Tier           int
	IsVideo        bool
	RequestID      uint64
	Version        uint64
	Revision       string
	Outcome        PreviewOutcome
	CleanupFailed  bool
	ThumbnailOnly  bool // Pixels are a cached linked thumbnail, not a copy/export source.
	ViewOnly       bool // Linked original pixels may be displayed, never copied or exported.
	Image          image.Image
	Animation      *PreviewAnimation // Selected Lightbox only.
	OriginalReason LightboxOriginalReason
}

// PreviewSession owns an opened repository and confined root. The selected
// repository and its database are trusted against replacement during opening.
// Opening can create directories, migrate SQLite and perform WAL bookkeeping.
// No adversarial database binding or cross-process freshness is guaranteed.
type PreviewSession struct{ inner *previewSession }

// PreviewSessionHooks contains per-session hooks for deterministic lifecycle
// failure tests. A nil hook leaves normal session behavior unchanged.
type PreviewSessionHooks struct {
	AfterClose func() error
}

// OpenPreviewSession opens an existing selected repository. On unsupported
// platforms or when secure file opening is unavailable it fails closed.
func OpenPreviewSession(selectedPath string) (*PreviewSession, error) {
	return OpenPreviewSessionWithHooks(selectedPath, PreviewSessionHooks{})
}

// OpenPreviewSessionWithHooks opens an existing repository with optional
// per-instance lifecycle hooks. Production callers should use
// OpenPreviewSession; hooks are intended for deterministic failure tests.
func OpenPreviewSessionWithHooks(selectedPath string, hooks PreviewSessionHooks) (*PreviewSession, error) {
	inner, err := openPreviewSession(selectedPath)
	if err != nil {
		return nil, err
	}
	inner.afterClose = hooks.AfterClose
	return &PreviewSession{inner: inner}, nil
}

// Lookup uses only an image ID and supported tier. It resolves the current
// revision itself and rechecks it before returning. The caller owns the image;
// retained images are not bounded by session admission. Cancellation cannot
// interrupt all filesystem, SQLite, or decoding work and has no hard deadline.
// Same-size, same-mtime source changes may not be detected before a rescan.
// A result is not guaranteed fresh after this call returns. Before publishing
// it to the UI, the caller must check cancellation and compare the result with
// the current request and selected image ID and tier. The caller must also
// capture the repository/session generation at dispatch and compare it with
// the current generation before publication. Echoed identity alone does not
// establish that a result is current.
func (s *PreviewSession) Lookup(ctx context.Context, request PreviewRequest) (PreviewResult, error) {
	img, revision, outcome, cleanupFailed, err := s.inner.lookupRevision(ctx, request.ImageID, request.Tier, "", true)
	return makePreviewResult(request, img, revision, outcome, cleanupFailed, err)
}

func makePreviewResult(request PreviewRequest, img image.Image, revision string, outcome previewOutcome, cleanupFailed bool, err error) (PreviewResult, error) {
	var publicOutcome PreviewOutcome
	switch outcome {
	case previewReady:
		publicOutcome = PreviewReady
	case previewMiss:
		publicOutcome = PreviewMiss
	case previewBusy:
		publicOutcome = PreviewBusy
	case previewCanceled:
		publicOutcome = PreviewCanceled
	case previewFailed:
		publicOutcome = PreviewFailed
	default:
		publicOutcome = PreviewFailed
		img, revision = nil, ""
		err = errors.Join(err, errors.New("invalid preview outcome"))
	}
	return PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Revision: revision, Outcome: publicOutcome, CleanupFailed: cleanupFailed, Image: img}, err
}

// Close cancels work and returns a completion signal; repeated calls agree.
func (s *PreviewSession) Close() <-chan struct{} { return s.inner.Close() }

// CloseError waits for Close completion and returns any resource-close errors.
func (s *PreviewSession) CloseError() error { <-s.Close(); return s.inner.closeErr }
