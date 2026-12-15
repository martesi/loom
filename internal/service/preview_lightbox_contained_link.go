package service

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
)

// A selected still can display a verified final link to an original inside
// the same pinned repository. This capability is never used by the cache,
// neighbour prefetch or export paths.
func (s *PreviewSession) lookupContainedLinkedOriginal(ctx context.Context, r PreviewRequest, selected previewSnapshotRow) (PreviewResult, error) {
	result, _ := makePreviewResult(r, nil, "", previewMiss, false, nil)
	p := s.inner
	if err := p.admit(ctx); err != nil {
		if err == errPreviewSessionBusy {
			result.Outcome = PreviewBusy
			return result, err
		}
		return scannedPNGError(result, err)
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer cancel()
	defer stop()
	pixels, animation, token, err := p.containedLinkedOriginal(work, r, selected)
	var cleanup *renditionCleanupError
	if errors.As(err, &cleanup) {
		result.Outcome, result.CleanupFailed = PreviewFailed, true
		return result, err
	}
	if canceled := errors.Join(ctx.Err(), p.ctx.Err()); canceled != nil {
		result.Outcome = PreviewCanceled
		return result, canceled
	}
	if err != nil {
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
	pixels, animation := decodeSelectedLightboxOriginal(ctx, data, ext)
	if err := ctx.Err(); err != nil {
		return nil, nil, "", err
	}
	if pixels == nil {
		return nil, nil, "", errPreviewSnapshotInvalid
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
		return "", errPreviewSnapshotInvalid
	}
	target := literal
	if filepath.IsAbs(target) {
		var err error
		target, err = filepath.Rel(root, target)
		if err != nil {
			return "", errPreviewSnapshotInvalid
		}
	} else {
		if filepath.VolumeName(target) != "" {
			return "", errPreviewSnapshotInvalid
		}
		target = filepath.Join(filepath.Dir(link), target)
	}
	first, _, _ := strings.Cut(target, string(filepath.Separator))
	if !filepath.IsLocal(target) || target == "." || strings.EqualFold(first, ".loom") {
		return "", errPreviewSnapshotInvalid
	}
	return target, nil
}

func sameLinkedEntryVersion(a, b os.FileInfo) bool {
	return a.Mode()&os.ModeSymlink != 0 && b.Mode()&os.ModeSymlink != 0 &&
		os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
