//go:build linux

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const (
	noFollowDirectoryFlags = syscall.O_RDONLY | syscall.O_DIRECTORY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC
	noFollowFileFlags      = syscall.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_CLOEXEC | syscall.O_NONBLOCK
	removeDirectoryFlag    = 0x200
)

type secureDirectory struct{ fd int }

type snapshotOutput struct {
	parent *secureDirectory
	dir    *secureDirectory
	name   string
	path   string
}

func openSecureDirectory(path string) (*secureDirectory, error) {
	if err := validateAbsoluteCleanPath(path); err != nil {
		return nil, err
	}
	fd, err := syscall.Open(string(filepath.Separator), noFollowDirectoryFlags, 0)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(path, string(filepath.Separator)), string(filepath.Separator))
	for _, part := range parts {
		if part == "" {
			continue
		}
		next, openErr := syscall.Openat(fd, part, noFollowDirectoryFlags, 0)
		_ = syscall.Close(fd)
		if openErr != nil {
			return nil, fmt.Errorf("open path component %q without following links: %w", part, openErr)
		}
		fd = next
	}
	return &secureDirectory{fd: fd}, nil
}

func (d *secureDirectory) openChildDirectory(name string) (*secureDirectory, error) {
	if err := validateLeaf(name); err != nil {
		return nil, err
	}
	fd, err := syscall.Openat(d.fd, name, noFollowDirectoryFlags, 0)
	if err != nil {
		return nil, err
	}
	return &secureDirectory{fd: fd}, nil
}

func (d *secureDirectory) readFile(name string, limit int64) ([]byte, error) {
	if err := validateLeaf(name); err != nil {
		return nil, err
	}
	fd, err := syscall.Openat(d.fd, name, noFollowFileFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("open file %q without following symlinks: %w", name, err)
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	var before syscall.Stat_t
	if err := syscall.Fstat(fd, &before); err != nil {
		return nil, err
	}
	if before.Mode&syscall.S_IFMT != syscall.S_IFREG || before.Size <= 0 || before.Size > limit {
		return nil, fmt.Errorf("%q must be a non-empty regular file no larger than %d bytes", name, limit)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	var after syscall.Stat_t
	if err := syscall.Fstat(fd, &after); err != nil {
		return nil, err
	}
	if int64(len(data)) != before.Size || int64(len(data)) > limit || !sameFileSnapshot(before, after) {
		return nil, errors.New("file changed while being read or exceeds size limit")
	}
	return data, nil
}

func sameFileSnapshot(before, after syscall.Stat_t) bool {
	return before.Dev == after.Dev && before.Ino == after.Ino && before.Size == after.Size &&
		before.Mtim == after.Mtim && before.Ctim == after.Ctim
}

func (d *secureDirectory) readNames() ([]string, error) {
	fd, err := syscall.Openat(d.fd, ".", noFollowDirectoryFlags, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "snapshot directory")
	defer file.Close()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for index, entry := range entries {
		names[index] = entry.Name()
	}
	sort.Strings(names)
	return names, nil
}

func (d *secureDirectory) writeFile(name string, data []byte, mode uint32) error {
	if err := validateLeaf(name); err != nil {
		return err
	}
	fd, err := syscall.Openat(d.fd, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, mode)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), name)
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	return errors.Join(writeErr, closeErr)
}

func (d *secureDirectory) Close() error {
	if d == nil || d.fd < 0 {
		return nil
	}
	err := syscall.Close(d.fd)
	d.fd = -1
	return err
}

func readRegularNoSymlinks(path string, limit int64) ([]byte, error) {
	if err := validateAbsoluteCleanPath(path); err != nil {
		return nil, err
	}
	parent, err := openSecureDirectory(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return parent.readFile(filepath.Base(path), limit)
}

func removeSecureDirectory(path string) error {
	if err := validateAbsoluteCleanPath(path); err != nil {
		return err
	}
	parent, err := openSecureDirectory(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer parent.Close()
	return removeDirectoryAt(parent.fd, filepath.Base(path))
}

func createSnapshotDirectory(path string) (*snapshotOutput, error) {
	if err := validateAbsoluteCleanPath(path); err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	if err := validateLeaf(name); err != nil {
		return nil, err
	}
	parent, err := openSecureDirectory(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("open output parent safely: %w", err)
	}
	var parentStat syscall.Stat_t
	if err := syscall.Fstat(parent.fd, &parentStat); err != nil {
		parent.Close()
		return nil, err
	}
	if parentStat.Uid != uint32(os.Geteuid()) || parentStat.Mode&0o022 != 0 {
		parent.Close()
		return nil, errors.New("output parent must be owned by the current user and not group/world writable")
	}
	if err := syscall.Mkdirat(parent.fd, name, 0o700); err != nil {
		parent.Close()
		return nil, fmt.Errorf("create new output directory: %w", err)
	}
	dir, err := parent.openChildDirectory(name)
	if err != nil {
		cleanupErr := removeDirectoryAt(parent.fd, name)
		parent.Close()
		return nil, errors.Join(fmt.Errorf("open created snapshot directory: %w", err), cleanupErr)
	}
	return &snapshotOutput{parent: parent, dir: dir, name: name, path: path}, nil
}

func (o *snapshotOutput) WriteFile(name string, data []byte, mode uint32) error {
	return o.dir.writeFile(name, data, mode)
}

func (o *snapshotOutput) Cleanup() error {
	if o == nil {
		return nil
	}
	removeErr := removeDirectoryAt(o.parent.fd, o.name)
	return errors.Join(removeErr, o.Close())
}

func (o *snapshotOutput) Close() error {
	if o == nil {
		return nil
	}
	return errors.Join(o.dir.Close(), o.parent.Close())
}

func removeDirectoryAt(parentFD int, name string) error {
	if err := validateLeaf(name); err != nil {
		return err
	}
	fd, err := syscall.Openat(parentFD, name, noFollowDirectoryFlags, 0)
	if err != nil {
		return err
	}
	dir := &secureDirectory{fd: fd}
	names, readErr := dir.readNames()
	if readErr != nil {
		dir.Close()
		return readErr
	}
	for _, child := range names {
		if err := removeEntryAt(dir.fd, child); err != nil {
			dir.Close()
			return err
		}
	}
	if err := dir.Close(); err != nil {
		return err
	}
	return unlinkat(parentFD, name, removeDirectoryFlag)
}

func removeEntryAt(parentFD int, name string) error {
	if err := validateLeaf(name); err != nil {
		return err
	}
	fd, err := syscall.Openat(parentFD, name, noFollowDirectoryFlags, 0)
	if err == nil {
		dir := &secureDirectory{fd: fd}
		names, readErr := dir.readNames()
		if readErr != nil {
			dir.Close()
			return readErr
		}
		for _, child := range names {
			if err := removeEntryAt(dir.fd, child); err != nil {
				dir.Close()
				return err
			}
		}
		if err := dir.Close(); err != nil {
			return err
		}
		return unlinkat(parentFD, name, removeDirectoryFlag)
	}
	if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
		return syscall.Unlinkat(parentFD, name)
	}
	return err
}

func unlinkat(dirfd int, name string, flags uintptr) error {
	namePointer, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_UNLINKAT, uintptr(dirfd), uintptr(unsafe.Pointer(namePointer)), flags, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func validateAbsoluteCleanPath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("path must be absolute and clean")
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return errors.New("path traversal is not allowed")
		}
	}
	return nil
}

func validateLeaf(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return errors.New("path component must be a non-empty basename")
	}
	return nil
}
