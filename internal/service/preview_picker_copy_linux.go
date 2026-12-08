//go:build linux

package service

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func pinPickerCopyName(p *confinedPreview, path string, links uint64, read bool) (*os.File, func() error, error) {
	file, err := openLinuxPreviewPinned(p, path, links, read)
	if err != nil {
		return nil, nil, err
	}
	return file, file.Close, nil
}

func pickerCopyIdentity(file *os.File) (string, uint64, error) {
	var info unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &info); err != nil {
		return "", 0, err
	}
	// Same identity format as store.FileIdentityAt; no name lookup.
	return fmt.Sprintf("%x:%x", uint64(info.Dev), uint64(info.Ino)), uint64(info.Nlink), nil
}
