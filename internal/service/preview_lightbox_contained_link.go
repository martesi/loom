package service

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
)

var (
	errLightboxLinkScope  = errors.New("linked original is outside preview scope")
	errLightboxLinkDecode = errors.New("linked original decode is unsupported")
	errLightboxLinkSize   = errors.New("linked original exceeds preview size limit")
)

// A selected still can display a verified final link to an original inside
// the same pinned repository. This capability is never used by the cache,
// neighbour prefetch or export paths.
func (s *PreviewSession) lookupContainedLinkedOriginal(ctx context.Context, r PreviewRequest, selected previewSnapshotRow) (PreviewResult, error) {
	result, _ := makePreviewResult(r, nil, "", previewMiss, false, nil)
	p := s.inner
	if err := p.admit(ctx); err != nil {
		return scannedPNGError(result, err)
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer cancel()
	defer stop()
	pixels, animation, token, handled, err := p.pickedLinkedOriginal(work, r, selected)
	if !handled {
		pixels, animation, token, err = p.containedLinkedOriginal(work, r, selected)
	}
	if canceled := errors.Join(ctx.Err(), p.ctx.Err()); canceled != nil {
		return scannedPNGError(result, canceled)
	}
	if err != nil {
		var cleanup *renditionCleanupError
		result.CleanupFailed = errors.As(err, &cleanup)
		switch {
		case errors.Is(err, errLightboxLinkScope):
			result.OriginalReason = LightboxOriginalLink
		case errors.Is(err, errLightboxLinkDecode):
			result.OriginalReason = LightboxOriginalCodec
		case errors.Is(err, errLightboxLinkSize):
			result.OriginalReason = LightboxOriginalSize
		case handled:
			result.OriginalReason = originalSourceReason(err)
		}
		return scannedPNGError(result, err)
	}
	if pixels != nil {
		result.Outcome, result.Image, result.Animation, result.Revision = PreviewReady, pixels, animation, token
		result.ViewOnly = true
	}
	return result, nil
}

func (p *previewSession) containedLinkedOriginal(ctx context.Context, r PreviewRequest, selected previewSnapshotRow) (image.Image, *PreviewAnimation, string, error) {
	ext := strings.ToLower(filepath.Ext(selected.path))
	if !lightboxStillExtension(ext) {
		return nil, nil, "", nil
	}
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return nil, nil, "", err
		}
		return nil, nil, "", errPreviewSnapshotBusy
	}
	target, err := p.snapshotContainedLink(ctx, r, selected)
	unlock()
	if err != nil {
		return nil, nil, "", err
	}
	data, before, err := p.readSmallRenditionSource(target.relative, selected, target.token, nil)
	if err != nil {
		return nil, nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, "", err
	}
	pixels, animation := decodeLightboxOriginal(ctx, data, ext)
	if err := ctx.Err(); err != nil {
		return nil, nil, "", err
	}
	if pixels == nil {
		return nil, nil, "", errLightboxLinkDecode
	}
	if _, _, err := p.readSmallRenditionSource(target.relative, selected, target.token, before); err != nil {
		return nil, nil, "", err
	}
	unlock, ok = tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return nil, nil, "", err
		}
		return nil, nil, "", errPreviewSnapshotBusy
	}
	defer unlock()
	current, err := p.snapshotContainedLink(ctx, r, selected)
	if err != nil {
		return nil, nil, "", err
	}
	if current.relative != target.relative || current.literal != target.literal || current.token != target.token ||
		!sameLinkedEntryVersion(target.info, current.info) {
		return nil, nil, "", errPreviewSnapshotStale
	}
	return pixels, animation, target.token, ctx.Err()
}

type containedLinkSnapshot struct {
	relative, literal, token string
	info                     os.FileInfo
}

func (p *previewSession) snapshotContainedLink(ctx context.Context, r PreviewRequest, selected previewSnapshotRow) (containedLinkSnapshot, error) {
	// The shared catalog check requires a registered final symlink, a current
	// fingerprint and a stat marker. It never follows the original.
	row, token, link, err := p.recordedLinkedPosterSource(ctx, r)
	if err != nil {
		return containedLinkSnapshot{}, err
	}
	if row != selected {
		return containedLinkSnapshot{}, errPreviewSnapshotStale
	}
	relative, err := filepath.Rel(p.root.path, row.path)
	if err != nil {
		return containedLinkSnapshot{}, err
	}
	literal, err := p.root.root.Readlink(relative)
	if err != nil {
		return containedLinkSnapshot{}, err
	}
	current, err := p.root.root.Lstat(relative)
	if err != nil {
		return containedLinkSnapshot{}, err
	}
	if !sameLinkedEntryVersion(link, current) {
		return containedLinkSnapshot{}, errPreviewSnapshotStale
	}
	target, err := confinedLinkTarget(p.root.path, relative, literal)
	if err != nil {
		return containedLinkSnapshot{}, err
	}
	return containedLinkSnapshot{relative: target, literal: literal, token: token, info: link}, nil
}

func confinedLinkTarget(root, link, literal string) (string, error) {
	// Reject spellings that could traverse a symlink before '..'. Only the
	// leading relative '..' components may be folded into the link's parent.
	if filepath.Clean(literal) != literal {
		return "", errLightboxLinkScope
	}
	target := literal
	if filepath.IsAbs(target) {
		var err error
		target, err = filepath.Rel(root, target)
		if err != nil {
			return "", errLightboxLinkScope
		}
	} else {
		if filepath.VolumeName(target) != "" {
			return "", errLightboxLinkScope
		}
		target = filepath.Join(filepath.Dir(link), target)
	}
	first, _, _ := strings.Cut(target, string(filepath.Separator))
	if !filepath.IsLocal(target) || target == "." || strings.EqualFold(first, ".loom") {
		return "", errLightboxLinkScope
	}
	return target, nil
}
