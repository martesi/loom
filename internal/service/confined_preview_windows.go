//go:build windows

package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func openPreviewRoot(path string) (*os.Root, error) { return os.OpenRoot(path) }

func openPreviewSource(p *confinedPreview, path string) (*os.File, error) {
	return openWindowsPreview(p, path, windows.FILE_READ_ATTRIBUTES)
}

func openPreviewFile(p *confinedPreview, path string) (*os.File, error) {
	return openWindowsPreview(p, path, windows.FILE_READ_ATTRIBUTES|windows.FILE_READ_DATA)
}

func statPreviewFile(p *confinedPreview, path string) (os.FileInfo, error) {
	file, err := openPreviewSource(p, path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if closeErr := file.Close(); closeErr != nil {
		return nil, errors.Join(err, closeErr)
	}
	return info, err
}

func openWindowsPreview(p *confinedPreview, path string, access uint32) (*os.File, error) {
	file, release, err := openWindowsPreviewPinned(p, path, access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, 1)
	if err != nil {
		return nil, err
	}
	if err := release(); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

// The caller owns the leaf and release. Retaining the ancestors also keeps
// both verified names attached to the root during a Picker Copy proof.
func openWindowsPreviewPinned(p *confinedPreview, path string, access, share, links uint32) (file *os.File, release func() error, err error) {
	return openWindowsPreviewPinnedLeaf(p, path, access, share, links, false)
}

func openWindowsPreviewPinnedLeaf(p *confinedPreview, path string, access, share, links uint32, follow bool) (file *os.File, release func() error, err error) {
	if !filepath.IsLocal(path) || path == "." || filepath.Clean(path) != path {
		return nil, nil, errInvalidPreviewFile
	}
	parts := strings.Split(path, string(filepath.Separator))
	for _, part := range parts {
		if part == "" || strings.TrimRight(part, " .") != part ||
			strings.IndexFunc(part, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>"|?*`, r) }) >= 0 {
			return nil, nil, errInvalidPreviewFile
		}
	}
	// Duplicate access to the trusted session root without reopening its name.
	dir, err := p.root.Open(".")
	if err != nil {
		return nil, nil, err
	}
	dirs := []*os.File{dir}
	closeDirs := func() error {
		var closeErr error
		for i := len(dirs) - 1; i >= 0; i-- {
			closeErr = errors.Join(closeErr, dirs[i].Close())
		}
		return closeErr
	}
	defer func() {
		if err != nil {
			if closeErr := closeDirs(); closeErr != nil {
				if follow {
					err = joinRenditionErrors(err, closeErr)
				} else {
					err = errors.Join(err, closeErr)
				}
			}
		}
	}()
	// Keep each inspected directory attached to its ancestor until the leaf
	// is opened. Subordinate directory handles deny rename/delete access.
	for _, part := range parts[:len(parts)-1] {
		next, err := openWindowsPreviewComponent(dir, part, true, windows.FILE_READ_ATTRIBUTES|windows.FILE_TRAVERSE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, 0)
		if err != nil {
			return nil, nil, err
		}
		dir = next
		dirs = append(dirs, dir)
	}
	if p.beforeWindowsLeaf != nil {
		p.beforeWindowsLeaf()
	}
	file, err = openWindowsPinnedComponentLeaf(dir, parts[len(parts)-1], false, access, share, links, windows.FILE_OPEN, follow)
	return file, closeDirs, err
}

func openWindowsPreviewComponent(parent *os.File, name string, directory bool, access, share, links uint32) (*os.File, error) {
	return openWindowsPinnedComponent(parent, name, directory, access, share, links, windows.FILE_OPEN)
}

func openWindowsPinnedComponent(parent *os.File, name string, directory bool, access, share, links, disposition uint32) (*os.File, error) {
	return openWindowsPinnedComponentLeaf(parent, name, directory, access, share, links, disposition, false)
}

func openWindowsPinnedComponentLeaf(parent *os.File, name string, directory bool, access, share, links, disposition uint32, follow bool) (*os.File, error) {
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, err
	}
	raw, err := parent.SyscallConn()
	if err != nil {
		return nil, err
	}
	var handle windows.Handle
	options := uint32(windows.FILE_SYNCHRONOUS_IO_NONALERT)
	if !follow {
		options |= windows.FILE_OPEN_REPARSE_POINT
	}
	if directory {
		options |= windows.FILE_DIRECTORY_FILE
	} else {
		options |= windows.FILE_NON_DIRECTORY_FILE
	}
	var openErr error
	if err := raw.Control(func(fd uintptr) {
		attrs := windows.OBJECT_ATTRIBUTES{
			RootDirectory: windows.Handle(fd),
			ObjectName:    objectName,
			Attributes:    windows.OBJ_CASE_INSENSITIVE,
		}
		attrs.Length = uint32(unsafe.Sizeof(attrs))
		openErr = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &attrs, &windows.IO_STATUS_BLOCK{}, nil,
			0, share, disposition, options, 0, 0)
	}); err != nil {
		return nil, err
	}
	if openErr != nil {
		if status, ok := openErr.(windows.NTStatus); ok {
			switch status.Errno() {
			case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND:
				openErr = syscall.ENOENT
			default:
				openErr = status.Errno()
			}
		}
		return nil, &os.PathError{Op: "open confined preview", Path: name, Err: openErr}
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		closeErr := windows.CloseHandle(handle)
		if follow {
			return nil, joinRenditionErrors(err, closeErr)
		}
		return nil, errors.Join(err, closeErr)
	}
	kind, err := windows.GetFileType(handle)
	isDirectory := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if err != nil || kind != windows.FILE_TYPE_DISK || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		isDirectory != directory || (!directory && !follow && info.NumberOfLinks != links) {
		closeErr := windows.CloseHandle(handle)
		if err == nil && closeErr == nil {
			return nil, errInvalidPreviewFile
		}
		if follow {
			return nil, joinRenditionErrors(errors.Join(errInvalidPreviewFile, err), closeErr)
		}
		return nil, errors.Join(errInvalidPreviewFile, err, closeErr)
	}
	return os.NewFile(uintptr(handle), name), nil
}

// openPreviewFile already rejects Windows reparse points and multi-link files.
func openRenditionSource(p *confinedPreview, path string) (*os.File, error) {
	return openPreviewFile(p, path)
}
