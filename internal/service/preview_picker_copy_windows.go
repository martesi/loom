//go:build windows

package service

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func pinPickerCopyName(p *confinedPreview, path string, links uint64, read bool) (*os.File, func() error, error) {
	access := uint32(windows.FILE_READ_ATTRIBUTES)
	if read {
		access |= windows.FILE_READ_DATA
	}
	// Both ordinary names stay pinned; deny writer and delete handles during proof.
	file, releaseDirs, err := openWindowsPreviewPinned(p, path, access, windows.FILE_SHARE_READ, uint32(links))
	if err != nil {
		return nil, nil, err
	}
	return file, func() error { return errors.Join(file.Close(), releaseDirs()) }, nil
}

func pickerCopyIdentity(file *os.File) (string, uint64, error) {
	var info windows.ByHandleFileInformation
	raw, err := file.SyscallConn()
	if err != nil {
		return "", 0, err
	}
	var statErr error
	if err := raw.Control(func(fd uintptr) {
		statErr = windows.GetFileInformationByHandle(windows.Handle(fd), &info)
	}); err != nil || statErr != nil {
		return "", 0, errors.Join(err, statErr)
	}
	// Same identity format as store.FileIdentityAt; no name lookup.
	return fmt.Sprintf("%08x:%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow),
		uint64(info.NumberOfLinks), nil
}
