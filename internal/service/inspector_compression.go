package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	return compressInspectorMedia(ctx, repoPath, asset, request, replace, compressionEncoder(asset))
}

func compressionEncoder(asset LibraryRow) func(context.Context, string, string, media.TranscodeOptions) error {
	processor := media.FFmpegProcessor{}
	if store.IsVideoFile(asset.FilePath) {
		return processor.TranscodeVideo
	}
	return processor.TranscodeStillImage
}

// CompressInspectorCopy applies a previously reviewed copy destination. An
// empty result for Skip is intentional and never invokes the encoder.
func CompressInspectorCopy(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, target CompressionCopyTarget, action CompressionCopyAction, reserved map[string]struct{}) ([]int64, error) {
	return compressInspectorCopy(ctx, repoPath, asset, request, target, action, reserved, compressionEncoder(asset))
}

func compressInspectorCopy(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, target CompressionCopyTarget, action CompressionCopyAction, reserved map[string]struct{}, encode func(context.Context, string, string, media.TranscodeOptions) error) ([]int64, error) {
	if filepath.Base(target.Name) != target.Name || filepath.Ext(target.Name) != request.TargetExt || !filepath.IsLocal(target.Name) {
		return nil, ErrCompressionDestinationChanged
	}
	if target.Exists {
		switch action {
		case CompressionSkip:
			return nil, nil
		case CompressionReplace:
			if !target.CanReplace {
				return nil, ErrCompressionDestinationChanged
			}
		case CompressionKeepBoth:
		default:
			return nil, ErrCompressionDestinationChanged
		}
	}
	return compressInspectorMediaTo(ctx, repoPath, asset, request, false, &target, action, reserved, encode)
}

func compressInspectorMedia(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, replace bool, encode func(context.Context, string, string, media.TranscodeOptions) error) ([]int64, error) {
	return compressInspectorMediaTo(ctx, repoPath, asset, request, replace, nil, "", nil, encode)
}

func compressInspectorMediaTo(ctx context.Context, repoPath string, asset LibraryRow, request MediaTranscodeRequest, replace bool, target *CompressionCopyTarget, action CompressionCopyAction, reserved map[string]struct{}, encode func(context.Context, string, string, media.TranscodeOptions) error) ([]int64, error) {
	if !InspectorCompressionSupported(asset.FilePath) {
		return nil, errors.New("compression requires supported source media")
	}
	if replace && !InspectorReplacementSupported(asset.FilePath) {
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
	scratch, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer scratch.Close()
	name := filepath.Base(dest)
	out, before, err := openRegularNativeSource(scratch, name)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	size := before.Size()
	if size == 0 {
		return nil, errors.New("compressed media is empty")
	}
	digest := sha256.New()
	n, err := io.Copy(digest, exportReader{ctx, io.NewSectionReader(out, 0, size)})
	if err != nil {
		return nil, err
	}
	after, err := scratch.Lstat(name)
	if err != nil {
		return nil, err
	}
	if n != size || !samePreviewFileVersion(before, after) {
		return nil, errors.New("compressed media changed during verification")
	}
	hash := hex.EncodeToString(digest.Sum(nil))
	encoded := exportReader{ctx, io.NewSectionReader(out, 0, size)}

	repo, unlock, err := openOperationRepoContext(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	defer repo.Close()
	if replace {
		if err := replaceInspectorRepresentation(ctx, repo, asset, originalIdentity, request.TargetExt, encoded, hash); err != nil {
			return nil, err
		}
		return []int64{asset.ID}, nil
	}
	if target == nil {
		return publishCompressedCopy(ctx, repo, asset, compressionCopyName(asset, request.TargetExt), encoded, size, hash)
	}
	if target.Exists && action == CompressionReplace {
		return replaceCompressionTarget(ctx, repo, asset, *target, encoded, hash)
	}
	name = target.Name
	if target.Exists && action == CompressionKeepBoth && target.base != "" {
		name = target.base
	}
	return publishCompressedCopyTo(ctx, repo, asset, name, encoded, size, hash, reserved, !target.Exists)
}

func publishCompressedCopy(ctx context.Context, repo *store.Repo, asset LibraryRow, name string, encoded io.Reader, size int64, hash string) ([]int64, error) {
	return publishCompressedCopyTo(ctx, repo, asset, name, encoded, size, hash, nil, false)
}

func publishCompressedCopyTo(ctx context.Context, repo *store.Repo, asset LibraryRow, name string, encoded io.Reader, size int64, hash string, reservedCopies map[string]struct{}, exact bool) (_ []int64, err error) {
	if err := repo.PrepareOperationLog(); err != nil {
		return nil, err
	}
	batchID, err := newImportBatchID()
	if err != nil {
		return nil, err
	}
	reserved, err := deferredImportMoveTargets(repo)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(repo.Path, name)
	if exact {
		if _, taken := reserved[target]; taken {
			return nil, ErrCompressionDestinationChanged
		}
	} else {
		for path := range reservedCopies {
			reserved[path] = struct{}{}
		}
		target, err = nextImportPath(repo.Path, name, reserved)
		if err != nil {
			return nil, err
		}
	}
	anchorDir := filepath.Join(repo.Path, ".loom", "import-anchors", batchID)
	targets, anchors, hashes := []string{target}, []string{filepath.Join(anchorDir, "000")}, []string{hash}
	if err := createImportIntent(repo, batchID, targets, anchors, hashes); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, recoverImportIntents(repo))
		}
	}()
	if err := os.MkdirAll(anchorDir, 0o700); err != nil {
		return nil, err
	}
	identity, err := writeImportStageFromReader(ctx, repo, batchID, 0, anchors[0], encoded, size, hash)
	if err != nil {
		return nil, err
	}
	// Recheck the original after potentially large staging I/O, while
	// holding the repository lock and before making the copy visible.
	if err := verifyCompressedSource(ctx, repo, asset); err != nil {
		return nil, err
	}
	var transfer importTransfer
	targets[0], err = publishPreparedStageWithRetry(ctx, repo, batchID, 0, anchors[0], target, identity, hash, &transfer, reserved, os.Link, !exact)
	if err != nil {
		return nil, fmt.Errorf("publish compressed copy: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return commitImportBatch(ctx, repo, batchID, targets, anchors, []string{identity}, hashes,
		[]importTransfer{transfer}, false, 0, 0, false, []clipboardPNGMetadata{{}})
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
