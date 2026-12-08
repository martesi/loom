package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxConfinedPreviewBytes int64 = 32 << 20

var errInvalidPreviewFile = errors.New("invalid preview file")

// confinedPreview only reads files under a selected root. os.Root confines
// symlinks, but permits in-root symlinks and does not exclude mounts or hard
// links. Opening the root itself assumes a trusted selection.
type confinedPreview struct {
	path string
	root *os.Root
	// Per-instance coordination seam for tests; set only before use.
	afterOpen         func()
	beforeWindowsLeaf func()
	openProc          func() (int, error)
	cacheReader       func(*os.File) io.Reader
	beforeReadlink    func()
	closeSymlink      func(*os.File) error
}

func openConfinedPreview(path string) (*confinedPreview, error) {
	if !filepath.IsAbs(path) {
		return nil, errInvalidPreviewFile
	}
	root, err := openPreviewRoot(path)
	if err != nil {
		return nil, err
	}
	return &confinedPreview{path: filepath.Clean(path), root: root}, nil
}

func (p *confinedPreview) Close() error { return p.root.Close() }

// sourceSnapshot reports metadata from the opened object, not necessarily the
// object currently named by storedPath after concurrent replacement.
func (p *confinedPreview) sourceSnapshot(storedPath string) (info os.FileInfo, err error) {
	if !filepath.IsAbs(storedPath) {
		return nil, errInvalidPreviewFile
	}
	rel, err := filepath.Rel(p.path, storedPath)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return nil, errInvalidPreviewFile
	}
	file, err := openPreviewSource(p, rel)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			info = nil
			err = errors.Join(err, closeErr)
		}
	}()
	if p.afterOpen != nil {
		p.afterOpen()
	}
	info, err = file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errInvalidPreviewFile
	}
	return info, nil
}

func (p *confinedPreview) cacheBytes(id int64, tier int, revision string, maxBytes int64) (data []byte, info os.FileInfo, err error) {
	name, err := previewCacheName(id, tier, revision)
	if err != nil || maxBytes <= 0 || maxBytes > maxConfinedPreviewBytes {
		return nil, nil, errInvalidPreviewFile
	}
	file, err := openPreviewFile(p, name)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			data = nil
			info = nil
			err = errors.Join(err, closeErr)
		}
	}()
	if p.afterOpen != nil {
		p.afterOpen()
	}
	before, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errInvalidPreviewFile
	}
	data, err = readPreviewBytes(file, before.Size(), maxBytes)
	if err != nil {
		return nil, nil, err
	}
	after, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	current, err := statPreviewFile(p, name)
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(before, current) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, nil, errInvalidPreviewFile
	}
	return data, after, nil
}

func previewCacheName(id int64, tier int, revision string) (string, error) {
	if id <= 0 || (tier != 320 && tier != 640 && tier != 1280 && tier != 2048) || len(revision) != 16 || strings.Trim(revision, "0123456789abcdef") != "" {
		return "", errInvalidPreviewFile
	}
	return filepath.Join(".loom", "thumbs", fmt.Sprintf("%d-%d-%s.webp", id, tier, revision)), nil
}

func readPreviewBytes(r io.Reader, size, maxBytes int64) ([]byte, error) {
	if size <= 0 || maxBytes <= 0 || maxBytes > maxConfinedPreviewBytes || size > maxBytes {
		return nil, errInvalidPreviewFile
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, errInvalidPreviewFile
	}
	return data, nil
}
