package service

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"loom/internal/store"
)

var (
	ErrNativeImportDropNotLocal    = errors.New("drop contains a path that is not a local media file")
	ErrNativeImportMoveUnsupported = errors.New("Move import is not available here. Choose Copy or Link in Settings")
)

type nativeImportSource struct {
	path     string
	identity string
	linkInfo os.FileInfo
}

// importNativePaths consumes paths selected through a native picker or file
// clipboard, not strings provided by the renderer.
func importNativePaths(repoPath string, paths []string, mode string, place bool, x, y float64) ([]int64, error) {
	return importNativePathBatch(repoPath, paths, mode, place, x, y, false, importCopyUnproven)
}

func importNativePathBatch(repoPath string, paths []string, mode string, place bool, x, y float64, localDrop bool, provenance importCopyProvenance) ([]int64, error) {
	if len(paths) == 0 || len(paths) > maxClipboardItems {
		return nil, fmt.Errorf("import must contain 1 to %d files", maxClipboardItems)
	}
	repoPath, err := filepath.Abs(repoPath)
	if err != nil {
		return nil, err
	}
	repoPath, err = filepath.EvalSymlinks(repoPath)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var total int
	media := make([]ClipboardMedia, 0, len(paths))
	sources := make([]nativeImportSource, 0, len(paths))
	for _, input := range paths {
		path, err := prepareNativeSource(repoPath, input, mode == importMove, localDrop)
		if err != nil {
			return nil, err
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		if mode == importLink {
			source, err := snapshotNativeLinkSource(path)
			if err != nil {
				return nil, err
			}
			sources = append(sources, source)
			continue
		}
		data, identity, err := readNativeImportSource(path, min(maxClipboardItemBytes, maxClipboardBatchSize-total))
		if err != nil {
			return nil, err
		}
		total += len(data)
		media = append(media, ClipboardMedia{Name: filepath.Base(path), Data: base64.StdEncoding.EncodeToString(data)})
		sources = append(sources, nativeImportSource{path: path, identity: identity})
	}
	return importPreparedBatch(repoPath, media, sources, mode, place, x, y, provenance, os.Symlink, os.Link)
}

// ImportDroppedMedia copies explicitly dropped local media, regardless of the
// picker preference. Check the offered path and its resolved authority before
// opening a source for content. Resolving a path can itself read metadata.
func ImportDroppedMedia(repoPath string, paths []string, place bool, x, y float64) ([]int64, error) {
	for _, path := range paths {
		if err := validateDroppedMediaPath(path); err != nil {
			return nil, err
		}
	}
	return importNativePathBatch(repoPath, paths, importCopy, place, x, y, true, importCopyUnproven)
}

func validateDroppedMediaPath(path string) error {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") ||
		!store.IsMediaFile(filepath.Base(path)) {
		return ErrNativeImportDropNotLocal
	}
	return nil
}

func resolveDroppedMediaPath(path string, resolve func(string) (string, error)) (string, error) {
	resolved, err := resolve(path)
	if err != nil {
		return "", err
	}
	if err := validateDroppedMediaPath(resolved); err != nil {
		return "", err
	}
	return resolved, nil
}

// ImportPickedMedia imports OS-picker selections into the repository root.
// MyGo supports Copy and Link; never reinterpret a saved Move as Copy.
func ImportPickedMedia(repoPath string, paths []string) ([]int64, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return nil, errors.New("picked media must have an absolute path")
		}
	}
	value, err := (&SettingsService{}).Get(repoPath, importModeSetting)
	if err != nil {
		return nil, err
	}
	mode, err := parseImportMode(value)
	if err != nil {
		return nil, err
	}
	if mode == importMove {
		return nil, ErrNativeImportMoveUnsupported
	}
	provenance := importCopyUnproven
	if mode == importCopy {
		provenance = importCopyPicker
	}
	return importNativePathBatch(repoPath, paths, mode, false, 0, 0, false, provenance)
}

// Link registers a live reference, not a snapshot of its bytes. Open the
// selected file to verify readability and pin the regular file for the stat.
func snapshotNativeLinkSource(path string) (nativeImportSource, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nativeImportSource{}, err
	}
	defer root.Close()
	file, info, err := openRegularNativeSource(root, filepath.Base(path))
	if err != nil {
		return nativeImportSource{}, fmt.Errorf("invalid native import file %q: %w", filepath.Base(path), err)
	}
	defer file.Close()
	source := nativeImportSource{path: path, linkInfo: info}
	if info.Size() == 0 {
		return nativeImportSource{}, errors.New("native import is empty")
	}
	if !source.currentLinkSource() {
		return nativeImportSource{}, errors.New("link source changed; left untouched")
	}
	return source, nil
}

func (source nativeImportSource) currentLinkSource() bool {
	info, err := os.Lstat(source.path)
	return err == nil && source.matchesLinkInfo(info)
}

func (source nativeImportSource) matchesLinkInfo(info os.FileInfo) bool {
	return source.linkInfo != nil && info.Mode().IsRegular() &&
		os.SameFile(source.linkInfo, info) && source.linkInfo.Size() == info.Size() &&
		source.linkInfo.ModTime().Equal(info.ModTime())
}

func readNativeImportSource(path string, limit int) ([]byte, string, error) {
	if !filepath.IsAbs(path) {
		return nil, "", fmt.Errorf("native import source must be an absolute path")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	f, before, err := openRegularNativeSource(root, filepath.Base(path))
	if err != nil {
		return nil, "", fmt.Errorf("invalid native import file %q: %w", filepath.Base(path), err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || len(data) > limit {
		return nil, "", fmt.Errorf("native import is empty or exceeds the remaining size limit")
	}
	now, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, now) || before.Size() != int64(len(data)) || !before.ModTime().Equal(now.ModTime()) {
		return nil, "", errors.Join(err, fmt.Errorf("native import source changed"))
	}
	return data, store.FileIdentityAt(path, now), nil
}

func openRegularNativeSource(root *os.Root, relative string) (*os.File, os.FileInfo, error) {
	file, err := openNativeSourceDescriptor(root, relative)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, errors.Join(err, file.Close(), errors.New("selected media is not a regular file"))
	}
	return file, info, nil
}
