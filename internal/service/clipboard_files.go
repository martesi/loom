package service

import (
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
func StageClipboardCopy(repoPath string, ids []int64, staging string) (result ClipboardCopy, err error) {
	ids = uniqueImageIDs(ids)
	if len(ids) == 0 || len(ids) > maxClipboardItems {
		return result, fmt.Errorf("select 1 to %d files to copy", maxClipboardItems)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		return result, err
	}
	defer repo.Close()
	images, err := repo.ListImagesByIDs(ids)
	if err != nil {
		return result, err
	}
	if len(images) != len(ids) {
		return result, fmt.Errorf("some selected assets are unavailable")
	}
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
	total := int64(0)
	paths := make([]string, 0, len(images))
	for i, image := range images {
		relative, err := filepath.Rel(repo.Path, image.FilePath)
		if err != nil || !filepath.IsLocal(relative) || image.Trashed || !store.IsMediaFile(relative) {
			return result, fmt.Errorf("selected media is unavailable inside the repository")
		}
		container := filepath.Join(dir, fmt.Sprint(i))
		if err := os.Mkdir(container, 0o700); err != nil {
			return result, err
		}
		destination := filepath.Join(container, filepath.Base(relative))
		count, err := copyClipboardFile(root, relative, destination, min(maxClipboardItemBytes, maxClipboardBatchSize-total))
		if err != nil {
			return result, err
		}
		total += count
		paths = append(paths, destination)
	}
	return ClipboardCopy{Directory: dir, Files: paths}, nil
}

func copyClipboardFile(root *os.Root, relative, destination string, limit int64) (int64, error) {
	// Reject special files before Open, then validate the opened entry again.
	entry, err := root.Stat(relative)
	if err != nil || !entry.Mode().IsRegular() {
		return 0, errors.Join(err, errors.New("selected media is not a regular file"))
	}
	source, info, err := openClipboardSource(root, relative)
	if err != nil {
		return 0, err
	}
	defer source.Close()
	if !os.SameFile(entry, info) || info.Size() <= 0 || info.Size() > limit {
		return 0, errors.New("selected media changed or is outside the clipboard size limits")
	}
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	written, err := io.Copy(target, io.LimitReader(source, limit+1))
	if err = errors.Join(err, target.Close()); err != nil {
		return 0, err
	}
	current, err := root.Stat(relative)
	if err != nil || !os.SameFile(info, current) || !info.ModTime().Equal(current.ModTime()) ||
		written != info.Size() || written != current.Size() {
		return 0, errors.Join(err, errors.New("selected media changed during the copy"))
	}
	return written, nil
}

func openClipboardSource(root *os.Root, relative string) (*os.File, os.FileInfo, error) {
	file, err := openClipboardDescriptor(root, relative)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, errors.Join(err, file.Close(), errors.New("selected media is not a regular file"))
	}
	return file, info, nil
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
	paths = slices.DeleteFunc(slices.Clone(paths), func(path string) bool {
		return !filepath.IsAbs(path) || !store.IsMediaFile(filepath.Base(path))
	})
	if len(paths) == 0 {
		return nil, errors.New("clipboard contains no local media files")
	}
	return importNativePaths(repoPath, paths, importCopy, place, x, y)
}
