package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"loom/internal/store"
)

const clipboardStagePrefix = "copy-"
const clipboardStageMarker = ".loom-native-clipboard"
const clipboardStageRetention = 24 * time.Hour

// ClipboardCopy holds a detached native file offer. Receivers can finish
// opening paths after the clipboard provider releases its representations.
type ClipboardCopy struct {
	Directory string
	Files     []string
}

// StageClipboardCopy copies only selected files that the repository root
// can open. Give each file its own directory to preserve duplicate names.
func StageClipboardCopy(repoPath string, ids []int64, staging string) (ClipboardCopy, error) {
	return StageClipboardCopyContext(context.Background(), repoPath, ids, staging, nil)
}

func StageClipboardCopyContext(ctx context.Context, repoPath string, ids []int64, staging string, progress func(FileBatchProgress)) (result ClipboardCopy, err error) {
	ids = uniqueImageIDs(ids)
	if len(ids) == 0 {
		return result, errors.New("select at least one file to copy")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return result, err
	}
	defer repo.Close()
	root, err := os.OpenRoot(repo.Path)
	if err != nil {
		return result, err
	}
	defer root.Close()
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp(staging, clipboardStagePrefix)
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	if err := os.WriteFile(filepath.Join(dir, clipboardStageMarker), nil, 0o600); err != nil {
		return result, err
	}
	buf := make([]byte, fileBatchBufferBytes)
	paths := make([]string, 0, len(ids))
	for batch := range slices.Chunk(ids, fileBatchPaths) {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		images, err := repo.ListImagesByIDs(batch)
		if err != nil {
			return result, err
		}
		if len(images) != len(batch) {
			return result, errors.New("some selected assets are unavailable")
		}
		for _, image := range images {
			reportFileBatchProgress(progress, "Copying", len(paths), len(ids))
			relative, err := filepath.Rel(repo.Path, image.FilePath)
			if err != nil || !filepath.IsLocal(relative) || image.Trashed || !store.IsMediaFile(relative) {
				return result, errors.New("selected media is unavailable inside the repository")
			}
			container := filepath.Join(dir, fmt.Sprint(len(paths)))
			if err := os.Mkdir(container, 0o700); err != nil {
				return result, err
			}
			destination := filepath.Join(container, filepath.Base(relative))
			if err := copyClipboardFile(ctx, root, relative, destination, buf); err != nil {
				return result, err
			}
			paths = append(paths, destination)
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	reportFileBatchProgress(progress, "Copying", len(paths), len(ids))
	return ClipboardCopy{Directory: dir, Files: paths}, nil
}

func copyClipboardFile(ctx context.Context, root *os.Root, relative, destination string, buf []byte) error {
	// Reject special files before Open, then validate the opened entry again.
	entry, err := root.Stat(relative)
	if err != nil || !entry.Mode().IsRegular() {
		return errors.Join(err, errors.New("selected media is not a regular file"))
	}
	source, info, err := openRegularNativeSource(root, relative)
	if err != nil {
		return err
	}
	defer source.Close()
	if !os.SameFile(entry, info) || info.Size() <= 0 {
		return errors.New("selected media changed or is empty")
	}
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	written, err := io.CopyBuffer(struct{ io.Writer }{target}, io.LimitReader(renditionSourceReader{ctx, source}, info.Size()), buf)
	if err = errors.Join(err, target.Close()); err != nil {
		return err
	}
	current, err := root.Stat(relative)
	if err != nil || !os.SameFile(info, current) || !info.ModTime().Equal(current.ModTime()) ||
		written != info.Size() || written != current.Size() {
		return errors.Join(err, errors.New("selected media changed during the copy"))
	}
	return ctx.Err()
}

// PruneClipboardCopies expires only staged directories from this app. Run
// after a new offer succeeds, not when a reader first requests old paths.
func PruneClipboardCopies(staging string, now time.Time) error {
	root, err := os.OpenRoot(staging)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return err
	}
	var cleanupErr error
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), clipboardStagePrefix) {
			continue
		}
		marker, err := root.Lstat(filepath.Join(entry.Name(), clipboardStageMarker))
		if err != nil || !marker.Mode().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		} else if now.Sub(info.ModTime()) >= clipboardStageRetention {
			cleanupErr = errors.Join(cleanupErr, root.RemoveAll(entry.Name()))
		}
	}
	return cleanupErr
}

// ImportClipboardFiles is a native path-list paste. Paste makes new files
// and metadata identities regardless of the import picker preference.
func ImportClipboardFiles(repoPath string, paths []string, place bool, x, y float64) ([]int64, error) {
	return ImportClipboardFilesContext(context.Background(), repoPath, paths, place, x, y, nil)
}

func ImportClipboardFilesContext(ctx context.Context, repoPath string, paths []string, place bool, x, y float64, progress func(FileBatchProgress)) ([]int64, error) {
	paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool {
		return !filepath.IsAbs(path) || !store.IsMediaFile(filepath.Base(path))
	})
	if len(paths) == 0 {
		return nil, errors.New("clipboard contains no local media files")
	}
	return importNativePathBatchContext(ctx, repoPath, paths, importCopy, place, x, y, false, importCopyClipboard, progress)
}
