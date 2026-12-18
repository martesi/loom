package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"loom/internal/store"
)

const CompressionCopyActionSetting = "image_tools.compress.file_exists"

type CompressionCopyAction string

const (
	CompressionAsk      CompressionCopyAction = "ask"
	CompressionReplace  CompressionCopyAction = "replace"
	CompressionKeepBoth CompressionCopyAction = "keep_both"
	CompressionSkip     CompressionCopyAction = "skip"
)

// ParseCompressionCopyAction reads the saved preference, not a per-run choice.
func ParseCompressionCopyAction(value string) CompressionCopyAction {
	switch action := CompressionCopyAction(value); action {
	case CompressionReplace, CompressionKeepBoth:
		return action
	default:
		return CompressionAsk
	}
}

var ErrCompressionDestinationChanged = errors.New("compressed copy destination changed; review the files and try again")

type CompressionCopyTarget struct {
	Name       string
	Exists     bool
	CanReplace bool
	base       string
	identity   string
	hash       string
	size       int64
}

func compressionCopyName(asset LibraryRow, extension string) string {
	return filepath.Base(strings.ReplaceAll(strings.TrimSuffix(filepath.Base(asset.FilePath), filepath.Ext(asset.FilePath))+extension, "\\", "/"))
}

// PlanCompressionCopies reserves a distinct name for each selected source.
// No selected original may be a destination, even for remembered Replace.
func PlanCompressionCopies(ctx context.Context, repoPath string, assets []LibraryRow, extension string) ([]CompressionCopyTarget, error) {
	root, err := os.OpenRoot(repoPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	key := func(path string) string {
		path = filepath.Clean(path)
		if runtime.GOOS == "windows" {
			return strings.ToLower(path)
		}
		return path
	}
	used := make(map[string]bool, 2*len(assets))
	for _, asset := range assets {
		used[key(asset.FilePath)] = true
	}
	plans := make([]CompressionCopyTarget, 0, len(assets))
	for _, asset := range assets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		base := compressionCopyName(asset, extension)
		name := base
		for i := 1; used[key(filepath.Join(repoPath, name))]; i++ {
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(base, extension), i, extension)
		}
		used[key(filepath.Join(repoPath, name))] = true
		plan := CompressionCopyTarget{Name: name, base: base}
		info, err := root.Lstat(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if err == nil {
			plan.Exists = true
			if info.Mode().IsRegular() && InspectorReplacementSupported(name) {
				plan.identity, plan.hash, plan.size, err = compressionTargetSnapshot(ctx, root, name)
				if err != nil {
					return nil, err
				}
				plan.CanReplace = plan.identity != "" && plan.hash != ""
			}
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func compressionTargetSnapshot(ctx context.Context, root *os.Root, name string) (string, string, int64, error) {
	file, before, err := openRegularNativeSource(root, name)
	if err != nil {
		return "", "", 0, err
	}
	defer file.Close()
	identity, err := representationIdentity(file)
	if err != nil {
		return "", "", 0, err
	}
	hash := sha256.New()
	n, err := io.Copy(hash, exportReader{ctx, io.NewSectionReader(file, 0, before.Size())})
	if err != nil {
		return "", "", 0, err
	}
	after, err := root.Lstat(name)
	if err != nil || n != before.Size() || !samePreviewFileVersion(before, after) {
		return "", "", 0, errors.Join(ErrCompressionDestinationChanged, err)
	}
	return identity, hex.EncodeToString(hash.Sum(nil)), n, nil
}

func replaceCompressionTarget(ctx context.Context, repo *store.Repo, source LibraryRow, plan CompressionCopyTarget, encoded io.Reader, hash string) ([]int64, error) {
	path := filepath.Join(repo.Path, plan.Name)
	if !plan.Exists || !plan.CanReplace || filepath.Clean(path) == filepath.Clean(source.FilePath) ||
		(runtime.GOOS == "windows" && strings.EqualFold(path, source.FilePath)) {
		return nil, ErrCompressionDestinationChanged
	}
	if err := verifyCompressedSource(ctx, repo, source); err != nil {
		return nil, err
	}
	target := LibraryRow{FilePath: path, FileSize: plan.size, SourceFingerprint: plan.hash, SourceRevision: 1}
	var fingerprint string
	err := repo.DB.QueryRowContext(ctx, `SELECT id, COALESCE(source_fingerprint,''), source_revision FROM images WHERE file_path = ? AND trashed = 0 AND import_undone = 0`, path).
		Scan(&target.ID, &fingerprint, &target.SourceRevision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil && fingerprint != plan.hash {
		return nil, ErrCompressionDestinationChanged
	}
	id, err := writeInspectorRepresentation(ctx, repo, target, plan.identity, filepath.Ext(path), encoded, hash)
	if errors.Is(err, ErrStaleImagePath) || errors.Is(err, store.ErrMoveCollision) {
		return nil, errors.Join(ErrCompressionDestinationChanged, err)
	}
	if err != nil {
		return nil, err
	}
	return []int64{id}, nil
}
