package service

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func pickedLinkFileStamp(file *os.File, id string) (string, error) {
	var info windows.ByHandleFileInformation
	raw, err := file.SyscallConn()
	if err != nil {
		return "", err
	}
	var statErr error
	if err := raw.Control(func(fd uintptr) {
		statErr = windows.GetFileInformationByHandle(windows.Handle(fd), &info)
	}); err != nil || statErr != nil {
		return "", errors.Join(err, statErr)
	}
	if info.CreationTime.LowDateTime == 0 && info.CreationTime.HighDateTime == 0 {
		return "", errPickedLinkUnstableIdentity
	}
	return fmt.Sprintf("%s:%08x%08x", id, info.CreationTime.HighDateTime, info.CreationTime.LowDateTime), nil
}

func openPickedLinkData(root *confinedPreview, name string, _ *os.File) (*os.File, func() error, error) {
	// The caller retains the metadata handle, which denies deletion and
	// replacement of the name during this read-open.
	return pinPickerCopyName(root, name, 0, true)
}
