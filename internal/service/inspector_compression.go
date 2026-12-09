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

// InspectorImageCompressionSupported limits native compression to still formats
// with a known decoder and hosts that can safely stage the original.
func InspectorImageCompressionSupported(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return LightboxExportSupported()
	default:
		return false
	}
}

// CompressInspectorImageCopy stages a verified original and imports one new
// asset. The normal import transaction owns its file, identity, and Undo.
func CompressInspectorImageCopy(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest) ([]int64, error) {
	return compressInspectorImageCopy(ctx, repoPath, asset, request, (media.FFmpegProcessor{}).TranscodeStillImage)
}

func compressInspectorImageCopy(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, encode func(context.Context, string, string, media.TranscodeOptions) error) ([]int64, error) {
	if !InspectorImageCompressionSupported(asset.FilePath) {
		return nil, errors.New("compression requires a supported still image")
	}
	switch request.TargetExt {
	case ".webp", ".jpg", ".avif", ".png":
	default:
		return nil, errors.New("unsupported compression format")
	}

	dir, err := os.MkdirTemp("", "loom-compress-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "original"+filepath.Ext(asset.FilePath))
	if err := SaveLightboxOriginal(ctx, repoPath, asset, source); err != nil {
		return nil, err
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
		return nil, errors.New("compressed image is empty or exceeds the import size limit")
	}
	if err := verifyCompressedCopySource(ctx, repoPath, asset); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(filepath.Base(asset.FilePath), filepath.Ext(asset.FilePath)) + request.TargetExt
	return (&ImageService{}).ImportMedia(repoPath, []ClipboardMedia{{
		Name: name, Data: base64.StdEncoding.EncodeToString(data),
	}}, false, 0, 0)
}

// verifyCompressedCopySource reopens the registered source under the same
// confinement as export and verifies its bytes after the encoder has run.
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
