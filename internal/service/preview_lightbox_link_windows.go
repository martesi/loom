package service

import (
	"os"

	"golang.org/x/sys/windows"
)

const lightboxLinkShare = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

var reopenLightboxFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

func pinLightboxLinkTarget(root *confinedPreview, relative string) (*os.File, error) {
	// The pinned repo and its parents keep the existing no-reparse open.
	// Only the selected final entry follows reparse points for metadata.
	file, release, err := openWindowsPreviewPinnedLeaf(root, relative, windows.FILE_READ_ATTRIBUTES, lightboxLinkShare, 1, true)
	if err != nil {
		return nil, err
	}
	if err := release(); err != nil {
		return nil, joinRenditionErrors(file.Close(), err)
	}
	return file, nil
}

func openPinnedLightboxLinkTarget(_ *confinedPreview, pinned *os.File) (*os.File, error) {
	// Reopen the verified disk-file handle, not the pathname.
	raw, err := pinned.SyscallConn()
	if err != nil {
		return nil, err
	}
	var handle uintptr
	var openErr error
	if err := raw.Control(func(fd uintptr) {
		handle, _, openErr = reopenLightboxFile.Call(fd, windows.GENERIC_READ, lightboxLinkShare, 0)
	}); err != nil {
		return nil, err
	}
	if handle == 0 || handle == uintptr(windows.InvalidHandle) {
		if openErr == nil {
			openErr = errInvalidPreviewFile
		}
		return nil, openErr
	}
	return os.NewFile(handle, "linked Lightbox original"), nil
}
