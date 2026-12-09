package service

import (
	"context"
	"encoding/base64"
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
	if err := (media.FFmpegProcessor{}).TranscodeStillImage(ctx, source, dest, media.TranscodeOptions{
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
	repo, err := store.OpenReadOnly(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	current, err := repo.GetImageByID(asset.ID)
	if err := errors.Join(err, repo.Close()); err != nil {
		return nil, err
	}
	if !exportMatchesSource(current, asset) {
		return nil, ErrStaleImagePath
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(filepath.Base(asset.FilePath), filepath.Ext(asset.FilePath)) + request.TargetExt
	return (&ImageService{}).ImportMedia(repoPath, []ClipboardMedia{{
		Name: name, Data: base64.StdEncoding.EncodeToString(data),
	}}, false, 0, 0)
}
