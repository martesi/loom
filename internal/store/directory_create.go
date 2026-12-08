package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

var (
	ErrInvalidDirectoryName   = errors.New("invalid folder name")
	ErrDirectoryParentChanged = errors.New("mounted folder changed")
)

// CreateDirectory creates one empty folder. Directories are not tracked in
// SQLite, and creating one does not register any media.
func (r *Repo) CreateDirectory(parentRelPath, name string) error {
	return createDirectory(r.Path, parentRelPath, name, nil)
}

// OpenMountedDirectory pins one directory inside the repository, without
// listing its contents. The caller closes it when that folder is unmounted.
func OpenMountedDirectory(repoPath, relative string) (*os.Root, error) {
	return openRepositoryDirectory(repoPath, relative)
}

// CreateDirectoryInMountedParent writes only to the directory pinned by the
// caller. A short duplicate keeps that identity live throughout the check and
// write even if UI navigation closes the mount. After the verified parent is
// opened, an external rename cannot redirect mkdir to a replacement path: the
// operation remains attached to the original opened directory.
func CreateDirectoryInMountedParent(repoPath, parentRelPath, name string, mounted *os.Root) error {
	if mounted == nil {
		return ErrDirectoryParentChanged
	}
	pin, err := mounted.OpenRoot(".")
	if err != nil {
		return errors.Join(ErrDirectoryParentChanged, err)
	}
	defer pin.Close()
	expected, err := pin.Stat(".")
	if err != nil {
		return errors.Join(ErrDirectoryParentChanged, err)
	}
	return createDirectory(repoPath, parentRelPath, name, expected)
}

func createDirectory(repoPath, parentRelPath, name string, expected os.FileInfo) error {
	if !validDirectoryName(name) {
		return fmt.Errorf("%w %q", ErrInvalidDirectoryName, name)
	}
	parent, err := openRepositoryDirectory(repoPath, parentRelPath)
	if err != nil {
		if expected != nil {
			return errors.Join(ErrDirectoryParentChanged, err)
		}
		return err
	}
	defer parent.Close()
	if expected != nil {
		actual, err := parent.Stat(".")
		if err != nil || !os.SameFile(expected, actual) {
			return errors.Join(ErrDirectoryParentChanged, err)
		}
	}
	return parent.Mkdir(name, 0o755)
}

func validDirectoryName(name string) bool {
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, `/\`) || strings.IndexByte(name, 0) >= 0 {
		return false
	}
	if runtime.GOOS != "windows" {
		return true
	}
	if strings.TrimRight(name, " .") != name || strings.ContainsAny(name, `<>:"|?*`) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	// Windows 11 can allow a DOS device name when it has an extension.
	// Check the stem too, so the reserved-name policy is stable across versions.
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.TrimRight(stem, " ")
	return stem == "" || filepath.IsLocal(stem)
}

func openRepositoryDirectory(repoPath, relative string) (*os.Root, error) {
	if relative == "" {
		relative = "."
	}
	if !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("folder path %q escapes repo root", relative)
	}
	root, err := os.OpenRoot(repoPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenRoot(relative)
}
