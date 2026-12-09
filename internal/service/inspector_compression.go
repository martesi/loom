package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/media"
	"loom/internal/store"
)

// InspectorCompressionSupported lists the source media that can be safely
// staged and compressed on this host.
func InspectorCompressionSupported(path string) bool {
	if store.IsVideoFile(path) {
		return LightboxExportSupported()
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return LightboxExportSupported()
	default:
		return false
	}
}

// CompressInspectorMedia stages a verified original, then imports a new asset
// or replaces the current representation. Both operations can be undone.
func CompressInspectorMedia(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, replace bool) ([]int64, error) {
	processor := media.FFmpegProcessor{}
	encode := processor.TranscodeStillImage
	if store.IsVideoFile(asset.FilePath) {
		encode = processor.TranscodeVideo
	}
	return compressInspectorMedia(ctx, repoPath, asset, request, replace, encode)
}

func compressInspectorMedia(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, replace bool, encode func(context.Context, string, string, media.TranscodeOptions) error) ([]int64, error) {
	if !InspectorCompressionSupported(asset.FilePath) {
		return nil, errors.New("compression requires supported source media")
	}
	if replace && !InspectorReplacementSupported() {
		return nil, ErrInspectorReplacementUnsupported
	}
	switch request.TargetExt {
	case ".mp4":
		if !store.IsVideoFile(asset.FilePath) {
			return nil, errors.New("video compression requires a video source")
		}
	case ".webp", ".jpg", ".avif", ".png":
		if store.IsVideoFile(asset.FilePath) {
			return nil, errors.New("video compression requires an MP4 output")
		}
	default:
		return nil, errors.New("unsupported compression format")
	}

	dir, err := os.MkdirTemp("", "loom-compress-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "original"+filepath.Ext(asset.FilePath))
	var identityOut *string
	var originalIdentity string
	if replace {
		identityOut = &originalIdentity
	}
	if err := saveLightboxOriginal(ctx, repoPath, asset, source, identityOut); err != nil {
		return nil, err
	}
	if replace {
		check := media.CheckStillReplacement
		if store.IsVideoFile(asset.FilePath) {
			check = media.CheckVideoReplacement
		}
		if err := check(ctx, source); err != nil {
			return nil, err
		}
	}
	dest := filepath.Join(dir, "compressed"+request.TargetExt)
	if err := encode(ctx, source, dest, media.TranscodeOptions{
		Quality: request.Quality, MaxWidth: request.MaxWidth, MaxHeight: request.MaxHeight,
	}); err != nil {
		return nil, err
	}
	out, err := os.Open(dest)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(out, maxClipboardItemBytes+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxClipboardItemBytes {
		return nil, errors.New("compressed media is empty or exceeds the size limit")
	}
	if replace {
		repo, unlock, err := openOperationRepoContext(ctx, repoPath)
		if err != nil {
			return nil, err
		}
		defer unlock()
		defer repo.Close()
		if err := replaceInspectorRepresentation(ctx, repo, asset, originalIdentity, request.TargetExt, data); err != nil {
			return nil, err
		}
		return []int64{asset.ID}, nil
	}
	name := strings.TrimSuffix(filepath.Base(asset.FilePath), filepath.Ext(asset.FilePath)) + request.TargetExt
	item := ClipboardMedia{Name: name, Data: base64.StdEncoding.EncodeToString(data)}
	if err := verifyCompressedCopySource(ctx, repoPath, asset); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return (&ImageService{}).ImportMedia(repoPath, []ClipboardMedia{item}, false, 0, 0)
}

func verifyCompressedCopySource(ctx context.Context, repoPath string, asset LibraryRow) (err error) {
	unlock, ready := store.TryLockRepoOperations(repoPath)
	if !ready {
		return errors.New("repository operation in progress")
	}
	defer unlock()
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, repo.Close()) }()
	return verifyCompressedSource(ctx, repo, asset)
}

// Recheck the original after encoding, under the caller's repository lock.
func verifyCompressedSource(ctx context.Context, repo *store.Repo, asset LibraryRow) (err error) {
	current, err := repo.GetImageByID(asset.ID)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(repo.Path, asset.FilePath)
	if err != nil || !filepath.IsLocal(relative) || exportPrivatePath(relative) || !exportMatchesSource(current, asset) {
		return ErrStaleImagePath
	}
	root, err := os.OpenRoot(repo.Path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	dir, err := openExportDirectory(root, filepath.Dir(relative))
	if err != nil {
		return errors.Join(ErrStaleImagePath, err)
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	name := filepath.Base(relative)
	source, before, err := openRegularNativeSource(dir, name)
	if err != nil {
		return errors.Join(ErrStaleImagePath, err)
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	digest := sha256.New()
	written, err := io.Copy(digest, io.LimitReader(exportReader{ctx, source}, before.Size()))
	if err != nil {
		return err
	}
	fresh, err := openExportDirectory(root, filepath.Dir(relative))
	if err != nil {
		return errors.Join(ErrStaleImagePath, err)
	}
	after, statErr := fresh.Lstat(name)
	if err := errors.Join(statErr, fresh.Close()); err != nil {
		return errors.Join(ErrStaleImagePath, err)
	}
	if written != before.Size() || !samePreviewFileVersion(before, after) ||
		asset.SourceFingerprint != hex.EncodeToString(digest.Sum(nil)) {
		return ErrStaleImagePath
	}
	return ctx.Err()
}
