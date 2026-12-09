package store

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func renameMoveEntry(from *os.Root, fromName string, to *os.Root, toName, identity string) error {
	parent, err := from.Open(".")
	if err != nil {
		return err
	}
	defer parent.Close()
	target, err := to.Open(".")
	if err != nil {
		return err
	}
	defer target.Close()
	name, err := windows.NewNTUnicodeString(fromName)
	if err != nil {
		return err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(parent.Fd()), ObjectName: name, Attributes: windows.OBJ_CASE_INSENSITIVE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var file windows.Handle
	if err := windows.NtCreateFile(&file, windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		&attrs, &windows.IO_STATUS_BLOCK{}, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0); err != nil {
		return moveWindowsError(err)
	}
	defer windows.CloseHandle(file)
	var attrsAtFile windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(file, &attrsAtFile); err != nil {
		return err
	}
	if attrsAtFile.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || identityFromHandle(file) != identity {
		return ErrMoveSourceChanged
	}
	utf16Name, err := windows.UTF16FromString(toName)
	if err != nil {
		return err
	}
	// FILE_RENAME_INFORMATION holds a trailing UTF-16 name relative to the
	// opened target directory. Replace stays false, including history replay.
	type renameInfo struct {
		Replace uint32
		Root    windows.Handle
		Length  uint32
		Name    uint16
	}
	size := unsafe.Sizeof(renameInfo{}) + uintptr(len(utf16Name))*2
	data := make([]byte, size)
	info := (*renameInfo)(unsafe.Pointer(&data[0]))
	a, aErr := parent.Stat()
	b, bErr := target.Stat()
	if aErr != nil {
		return aErr
	}
	if bErr != nil {
		return bErr
	}
	if !os.SameFile(a, b) {
		info.Root = windows.Handle(target.Fd())
	}
	info.Length = uint32((len(utf16Name) - 1) * 2)
	copy(unsafe.Slice(&info.Name, len(utf16Name)), utf16Name)
	return moveWindowsError(windows.NtSetInformationFile(file, &windows.IO_STATUS_BLOCK{},
		&data[0], uint32(len(data)), windows.FileRenameInformation))
}

func moveWindowsError(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		if code := status.Errno(); code == windows.ERROR_ALREADY_EXISTS || code == windows.ERROR_FILE_EXISTS {
			return syscall.EEXIST
		} else {
			return code
		}
	}
	return err
}
