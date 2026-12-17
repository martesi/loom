package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Only native selected Lightbox slides may follow a verified original link.
// This never serves cache generation, neighbor prefetch, or file actions.
func (s *PreviewSession) lookupLinkedLightboxOriginal(ctx context.Context, r PreviewRequest, selected previewSnapshotRow, decoder OriginalJPEGDecoder) (PreviewResult, error) {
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
	pixels, animation, token, err := p.readLinkedLightboxOriginal(work, r, selected, decoder)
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

func (p *previewSession) readLinkedLightboxOriginal(ctx context.Context, r PreviewRequest, selected previewSnapshotRow, decoder OriginalJPEGDecoder) (image.Image, *PreviewAnimation, string, error) {
	link, err := p.snapshotLightboxLink(ctx, r, &selected)
	if err != nil {
		return nil, nil, "", err
	}
	var pixels image.Image
	var animation *PreviewAnimation
	err = p.withVerifiedLinkedStill(ctx, r, link, func(data []byte) error {
		ext := strings.ToLower(filepath.Ext(selected.path))
		pixels, animation = decodeSelectedLightboxOriginal(ctx, data, ext)
		if pixels == nil && decoder != nil && (ext == ".jpg" || ext == ".jpeg") {
			pixels = tryLargeLightboxJPEG(ctx, data, decoder)
		}
		if pixels == nil {
			pixels = tryLargePortableJPEG(ctx, data, ext, rgbaLightboxJPEG)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if pixels == nil {
			return previewOriginalDecodeError{nativeDecodeFailure("original_decode", selected.path, data)}
		}
		return nil
	})
	if err != nil {
		return nil, nil, "", err
	}
	return pixels, animation, link.token, nil
}

// Pass detached bytes to a native decoder only while the registered link,
// pinned regular target and source fingerprint agree. Recheck after decoding
// before either native surface is allowed to publish pixels.
func (p *previewSession) withVerifiedLinkedStill(ctx context.Context, r PreviewRequest, link lightboxLinkSnapshot, decode func([]byte) error) (err error) {
	pinned, err := pinLightboxLinkTarget(p.root, link.relative)
	if err != nil {
		return markPreviewMissingPath(err)
	}
	defer closeLightboxLinkFile(pinned, &err)
	before, err := pinned.Stat()
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() || previewRevision(link.row.path, before.Size(), before.ModTime(), link.row.revision) != link.token {
		return errPreviewSnapshotStale
	}
	if before.Size() > scannedPNGByteLimit {
		return LightboxOriginalByteLimit
	}
	if before.Size() <= 0 {
		return LightboxOriginalDecode
	}
	if err := p.checkLightboxLink(ctx, r, link, before); err != nil {
		return err
	}
	file, err := openPinnedLightboxLinkTarget(p.root, pinned)
	if err != nil {
		return markPreviewMissingPath(err)
	}
	defer closeLightboxLinkFile(file, &err)
	if p.root.afterOpen != nil {
		p.root.afterOpen()
	}
	var data bytes.Buffer
	data.Grow(int(before.Size()))
	if err := copyVerifiedRenditionSource(ctx, &data, file, before, link.row.fingerprint); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := decode(data.Bytes()); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := copyVerifiedRenditionSource(ctx, io.Discard, file, before, link.row.fingerprint); err != nil {
		return err
	}
	if err := p.checkLightboxLink(ctx, r, link, before); err != nil {
		return err
	}
	return ctx.Err()
}

type lightboxLinkSnapshot struct {
	row                      previewSnapshotRow
	relative, literal, token string
	info                     os.FileInfo
}

func (p *previewSession) snapshotLightboxLink(ctx context.Context, r PreviewRequest, selected *previewSnapshotRow) (lightboxLinkSnapshot, error) {
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if err := ctx.Err(); err != nil {
			return lightboxLinkSnapshot{}, err
		}
		return lightboxLinkSnapshot{}, errPreviewSnapshotBusy
	}
	defer unlock()
	// The catalog check requires a registered final symlink, a current
	// fingerprint and a stat marker. It never follows the original.
	row, token, link, err := p.recordedLinkedPosterSource(ctx, r)
	if err != nil {
		return lightboxLinkSnapshot{}, err
	}
	if selected != nil && row != *selected {
		return lightboxLinkSnapshot{}, errPreviewSnapshotStale
	}
	relative, err := filepath.Rel(p.root.path, row.path)
	if err != nil {
		return lightboxLinkSnapshot{}, err
	}
	literal, err := p.root.root.Readlink(relative)
	if err != nil {
		return lightboxLinkSnapshot{}, err
	}
	current, err := p.root.root.Lstat(relative)
	if err != nil {
		return lightboxLinkSnapshot{}, err
	}
	if !sameLinkedEntryVersion(link, current) {
		return lightboxLinkSnapshot{}, errPreviewSnapshotStale
	}
	return lightboxLinkSnapshot{row: row, relative: relative, literal: literal, token: token, info: link}, nil
}

func (p *previewSession) checkLightboxLink(ctx context.Context, r PreviewRequest, first lightboxLinkSnapshot, target os.FileInfo) (err error) {
	current, err := pinLightboxLinkTarget(p.root, first.relative)
	if err != nil {
		return err
	}
	defer closeLightboxLinkFile(current, &err)
	info, err := current.Stat()
	if err != nil {
		return err
	}
	next, err := p.snapshotLightboxLink(ctx, r, &first.row)
	if err != nil {
		return err
	}
	if !samePreviewFileVersion(target, info) || first.literal != next.literal || first.token != next.token ||
		!sameLinkedEntryVersion(first.info, next.info) {
		return errPreviewSnapshotStale
	}
	return nil
}

func closeLightboxLinkFile(file *os.File, err *error) {
	*err = joinRenditionErrors(*err, file.Close())
}

func sameLinkedEntryVersion(a, b os.FileInfo) bool {
	return a.Mode()&os.ModeSymlink != 0 && b.Mode()&os.ModeSymlink != 0 &&
		os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
