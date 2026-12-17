package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/media"
)

const scannedPNGByteLimit = 8 << 20

var scannedPNGEncoder = make(chan struct{}, 1)

type encodeScannedPNG func(context.Context, []byte, int, int) ([]byte, error)

// LookupScannedPNG is for a selected still after an explicit successful Rescan.
// It never writes a cache entry; the usual cache-only Lookup stays unchanged.
func (s *PreviewSession) LookupScannedPNG(ctx context.Context, r PreviewRequest) (PreviewResult, error) {
	return s.lookupScannedPNG(ctx, r, (media.FFmpegProcessor{}).PreviewPNG)
}

func (s *PreviewSession) lookupScannedPNG(ctx context.Context, r PreviewRequest, encode encodeScannedPNG) (result PreviewResult, err error) {
	result, err = s.Lookup(ctx, r)
	if result.Outcome != PreviewMiss || r.IsVideo || r.Tier != 640 {
		return result, err
	}
	p := s.inner
	if err = p.admit(ctx); err != nil {
		result.Outcome = PreviewFailed
		if err == errPreviewSessionBusy {
			result.Outcome = PreviewBusy
		}
		if ctx.Err() != nil || p.ctx.Err() != nil {
			result.Outcome = PreviewCanceled
		}
		return result, err
	}
	defer func() { <-previewSessionGlobalSlots; <-p.slots; p.work.Done() }()
	work, cancel := context.WithTimeout(ctx, stillRenditionDeadline)
	stop := context.AfterFunc(p.ctx, cancel)
	defer func() { stop(); cancel() }()
	// Cancel a closed session even if the AfterFunc has not run yet.
	defer func() {
		if cancelled := errors.Join(ctx.Err(), p.ctx.Err()); cancelled != nil {
			result.Outcome, result.Image, result.Revision = PreviewCanceled, nil, ""
			err = errors.Join(err, cancelled)
		}
	}()
	select {
	case scannedPNGEncoder <- struct{}{}:
		defer func() { <-scannedPNGEncoder }()
	default:
		result.Outcome = PreviewBusy
		return result, errPreviewSessionBusy
	}
	data, info, revision, err := p.scannedPNGSnapshot(work, r, nil, "")
	if err != nil {
		return scannedPNGError(result, err)
	}
	image, err := encodeProvenPNG(work, data, r.Tier, encode)
	if err != nil {
		return scannedPNGError(result, err)
	}
	if _, _, _, err := p.scannedPNGSnapshot(work, r, info, revision); err != nil {
		return scannedPNGError(result, err)
	}
	result.Outcome, result.Image, result.Revision = PreviewReady, image, revision
	return result, nil
}

func encodeProvenPNG(ctx context.Context, data []byte, tier int, encode encodeScannedPNG) (image.Image, error) {
	if !admitScannedPNGChunks(data) {
		return nil, errPreviewSnapshotInvalid
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validPreviewDimensions(config.Width, config.Height) {
		return nil, errPreviewSnapshotInvalid
	}
	encoded, err := encode(ctx, data, tier, scannedPNGByteLimit)
	if err != nil {
		return nil, err
	}
	return decodePreviewWebP(ctx, encoded)
}

func scannedPNGError(result PreviewResult, err error) (PreviewResult, error) {
	switch snapshotOperationOutcome(err) {
	case previewMiss:
		result.Outcome = PreviewMiss
	case previewBusy:
		result.Outcome = PreviewBusy
	case previewCanceled:
		result.Outcome = PreviewCanceled
	default:
		result.Outcome = PreviewFailed
	}
	return result, err
}

func (p *previewSession) scannedPNGSnapshot(ctx context.Context, r PreviewRequest, expected os.FileInfo, revision string) ([]byte, os.FileInfo, string, error) {
	unlock, ok := tryPreviewReadLocks(ctx, p.repo.Path, r.ImageID)
	if !ok {
		if ctx.Err() != nil {
			return nil, nil, "", ctx.Err()
		}
		return nil, nil, "", errPreviewSnapshotBusy
	}
	defer unlock()

	row, token, err := previewResolveSource(ctx, p.repo, p.root, r.ImageID, r.Tier)
	if err != nil {
		return nil, nil, "", err
	}
	if (revision != "" && token != revision) || !strings.EqualFold(filepath.Ext(row.path), ".png") {
		return nil, nil, "", errPreviewSnapshotStale
	}
	var owned bool
	if err = p.repo.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM import_file_ownership WHERE image_id = ?)`, r.ImageID).Scan(&owned); err != nil {
		return nil, nil, "", err
	}
	relative, err := filepath.Rel(p.root.path, row.path)
	first, _, _ := strings.Cut(relative, string(filepath.Separator))
	if err != nil || !filepath.IsLocal(relative) || strings.EqualFold(first, ".loom") || owned {
		return nil, nil, "", errPreviewSnapshotStale
	}
	data, info, err := p.readSmallRenditionSource(relative, row, token, expected)
	if err != nil {
		return nil, nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, "", err
	}
	return data, info, token, nil
}

// The digest is over the exact detached bytes supplied to the decoder, not a later
// raw pathname read. Reopening the name uses the same strict descriptor rules.
func (p *previewSession) readSmallRenditionSource(relative string, row previewSnapshotRow, token string, expected os.FileInfo) ([]byte, os.FileInfo, error) {
	return p.readRenditionSourceWithin(context.Background(), relative, row, token, expected, scannedPNGByteLimit)
}

func (p *previewSession) readRenditionSourceWithin(ctx context.Context, relative string, row previewSnapshotRow, token string, expected os.FileInfo, byteLimit int64) (data []byte, info os.FileInfo, err error) {
	file, err := openRenditionSource(p.root, relative)
	if err != nil {
		return nil, nil, markPreviewMissingPath(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			data, info, err = nil, nil, joinRenditionErrors(err, closeErr)
		}
	}()
	info, err = file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if (expected != nil && !os.SameFile(expected, info)) ||
		previewRevision(row.path, info.Size(), info.ModTime(), row.revision) != token {
		return nil, nil, errPreviewSnapshotStale
	}
	var digest []byte
	if expected == nil {
		if info.Size() <= 0 || info.Size() > byteLimit {
			return nil, nil, errInvalidPreviewFile
		}
		reader := renditionSourceReader{ctx, file}
		data = make([]byte, int(info.Size()))
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, nil, err
		}
		var excess [1]byte
		if _, err := io.ReadFull(reader, excess[:]); err != io.EOF {
			if err != nil {
				return nil, nil, err
			}
			return nil, nil, errPreviewSnapshotStale
		}
		hash := sha256.Sum256(data)
		digest = hash[:]
	} else {
		// Revalidation need not retain a second copy of the source bytes.
		hash := sha256.New()
		n, err := io.Copy(hash, io.LimitReader(renditionSourceReader{ctx, file}, min(info.Size(), byteLimit)+1))
		if err != nil {
			return nil, nil, err
		}
		if n != info.Size() || n > byteLimit {
			return nil, nil, errPreviewSnapshotStale
		}
		digest = hash.Sum(nil)
	}
	if hex.EncodeToString(digest) != row.fingerprint {
		return nil, nil, errPreviewSnapshotStale
	}
	current, err := openRenditionSource(p.root, relative)
	if err != nil {
		return nil, nil, markPreviewMissingPath(err)
	}
	defer func() {
		if closeErr := current.Close(); closeErr != nil {
			data, info, err = nil, nil, joinRenditionErrors(err, closeErr)
		}
	}()
	named, err := current.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(info, named) || info.Size() != named.Size() || !info.ModTime().Equal(named.ModTime()) {
		return nil, nil, errPreviewSnapshotStale
	}
	return data, info, nil
}
