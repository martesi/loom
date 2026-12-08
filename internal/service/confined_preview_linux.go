//go:build linux

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

func openPreviewRoot(path string) (*os.Root, error) { return os.OpenRoot(path) }

// O_PATH obtains metadata without invoking a device's open method.
func openPreviewSource(p *confinedPreview, path string) (*os.File, error) {
	for range 40 {
		file, err := p.root.OpenFile(path, unix.O_PATH, 0)
		if err != nil {
			return nil, err
		}
		info, err := file.Stat()
		if err != nil {
			if closeErr := file.Close(); closeErr != nil {
				return nil, errors.Join(err, closeErr)
			}
			return nil, err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return file, nil
		}
		if p.beforeReadlink != nil {
			p.beforeReadlink()
		}
		target, readErr := p.root.Readlink(path)
		var closeErr error
		if p.closeSymlink != nil {
			closeErr = p.closeSymlink(file)
		} else {
			closeErr = file.Close()
		}
		if closeErr != nil {
			return nil, errors.Join(readErr, closeErr)
		}
		if readErr != nil {
			return nil, readErr
		}
		if filepath.IsAbs(target) {
			return nil, errInvalidPreviewFile
		}
		path = filepath.Join(filepath.Dir(path), target)
		if !filepath.IsLocal(path) {
			return nil, errInvalidPreviewFile
		}
	}
	return nil, errInvalidPreviewFile
}

// Reopen only a pinned regular file, through a verified procfs directory.
// Environments without procfs fail closed. Mounts are assumed trusted.
func openPreviewFile(p *confinedPreview, path string) (result *os.File, err error) {
	pinned, err := openPreviewSource(p, path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := pinned.Close(); closeErr != nil {
			if result != nil {
				closeErr = errors.Join(closeErr, result.Close())
				result = nil
			}
			err = errors.Join(err, closeErr)
		}
	}()
	info, err := pinned.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errInvalidPreviewFile
	}
	openProc := p.openProc
	if openProc == nil {
		openProc = func() (int, error) { return unix.Open("/proc/self/fd", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0) }
	}
	proc, err := openProc()
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := unix.Close(proc); closeErr != nil {
			if result != nil {
				closeErr = errors.Join(closeErr, result.Close())
				result = nil
			}
			err = errors.Join(err, closeErr)
		}
	}()
	var fs unix.Statfs_t
	if err := unix.Fstatfs(proc, &fs); err != nil {
		return nil, err
	}
	if fs.Type != unix.PROC_SUPER_MAGIC {
		return nil, errInvalidPreviewFile
	}
	fd, err := unix.Openat(proc, strconv.FormatUint(uint64(pinned.Fd()), 10), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "preview")
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		closeErr := file.Close()
		if err == nil {
			err = errInvalidPreviewFile
		}
		return nil, errors.Join(err, closeErr)
	}
	return file, nil
}

func statPreviewFile(p *confinedPreview, path string) (os.FileInfo, error) {
	return p.root.Stat(path)
}
