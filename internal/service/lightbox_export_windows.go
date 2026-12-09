package service

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func publishLightboxExport(file, parent *os.File, leaf string) error {
	// Use the same structure as Go's rooted Link implementation, but the
	// file is already open: no staging name is resolved here.
	type fileLinkInformation struct {
		replaceIfExists bool
		rootDirectory   windows.Handle
		fileNameLength  uint32
		fileName        [syscall.MAX_PATH]uint16
	}
	const fileLinkInformationClass = 11
	name, err := windows.UTF16FromString(leaf)
	if err != nil {
		return err
	}
	if len(name) > syscall.MAX_PATH {
		return ErrLightboxExportPath
	}
	link := fileLinkInformation{
		rootDirectory:  windows.Handle(parent.Fd()),
		fileNameLength: uint32((len(name) - 1) * 2),
	}
	copy(link.fileName[:], name)
	err = windows.NtSetInformationFile(windows.Handle(file.Fd()), &windows.IO_STATUS_BLOCK{},
		(*byte)(unsafe.Pointer(&link)), uint32(unsafe.Sizeof(link)), fileLinkInformationClass)
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
