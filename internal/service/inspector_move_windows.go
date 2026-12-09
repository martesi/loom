package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"loom/internal/store"
)

func openInspectorMove(repoPath string, entry inspectorMoveStep) (m *InspectorMove, err error) {
	for _, path := range []string{entry.OldPath, entry.NewPath} {
		if clean, err := store.MovePath(path); err != nil || clean != path {
			return nil, store.ErrInvalidMovePath
		}
	}
	if entry.Identity == "" || entry.OldPath == entry.NewPath {
		return nil, store.ErrMoveSourceChanged
	}
	root, err := openWindowsMoveRoot(repoPath)
	if err != nil {
		return nil, err
	}
	move := &InspectorMove{repoPath: repoPath, entry: entry, held: []*os.File{root}}
	defer func() {
		if err != nil {
			move.Close()
		}
	}()
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
	var attrs windows.ByHandleFileInformation
	pin := func(rel string) (*os.File, error) {
		dir := root
		parent := filepath.Dir(rel)
		if parent == "." {
			return dir, nil
		}
		for _, name := range strings.Split(parent, string(filepath.Separator)) {
			next, err := openWindowsPreviewComponent(dir, name, true, windows.FILE_READ_ATTRIBUTES|windows.FILE_TRAVERSE, share, 0)
			if err != nil {
				return nil, err
			}
			dir = next
			move.held = append(move.held, dir)
		}
		return dir, nil
	}
	move.from, err = pin(entry.OldPath)
	if err != nil {
		return nil, errors.Join(store.ErrMoveSourceChanged, err)
	}
	move.to, err = pin(entry.NewPath)
	if err != nil {
		return nil, errors.Join(store.ErrInvalidMovePath, err)
	}
	if !moveDirectoryMatches(move.from, filepath.Join(repoPath, filepath.Dir(entry.OldPath))) {
		return nil, store.ErrMoveSourceChanged
	}
	if !moveDirectoryMatches(move.to, filepath.Join(repoPath, filepath.Dir(entry.NewPath))) {
		return nil, store.ErrInvalidMovePath
	}
	move.file, err = openWindowsPreviewComponent(move.from, filepath.Base(entry.OldPath), false,
		windows.DELETE|windows.FILE_READ_ATTRIBUTES, share, 1)
	if err != nil {
		return nil, err
	}
	move.held = append(move.held, move.file)
	if err = windows.GetFileInformationByHandle(windows.Handle(move.file.Fd()), &attrs); err != nil {
		return nil, err
	}
	if fmt.Sprintf("%08x:%08x%08x", attrs.VolumeSerialNumber, attrs.FileIndexHigh, attrs.FileIndexLow) != entry.Identity {
		return nil, store.ErrMoveSourceChanged
	}
	return move, nil
}

func openWindowsMoveRoot(repoPath string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(repoPath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES|windows.FILE_TRAVERSE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	var attrs windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &attrs); err != nil ||
		attrs.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attrs.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return nil, errors.Join(store.ErrMoveSourceChanged, err, windows.CloseHandle(h))
	}
	root := os.NewFile(uintptr(h), repoPath)
	if !moveDirectoryMatches(root, repoPath) {
		return nil, errors.Join(store.ErrMoveSourceChanged, root.Close())
	}
	return root, nil
}

// Normalized handle names reject DOS aliases that could bypass catalog path
// comparison despite resolving to a real, non-reparse directory.
func moveDirectoryMatches(dir *os.File, want string) bool {
	size := uint32(512)
	for size <= 32768 {
		path := make([]uint16, size)
		n, err := windows.GetFinalPathNameByHandle(windows.Handle(dir.Fd()), &path[0], size, 0)
		if err != nil || n == 0 {
			return false
		}
		if n >= size {
			size = n + 1
			continue
		}
		got := windows.UTF16ToString(path[:n])
		const uncPrefix = `\\?\UNC\`
		if strings.HasPrefix(got, uncPrefix) {
			got = `\\` + strings.TrimPrefix(got, uncPrefix)
		}
		got = strings.TrimPrefix(got, `\\?\`)
		return strings.EqualFold(filepath.Clean(got), filepath.Clean(want))
	}
	return false
}

func (m *InspectorMove) rename(reverse bool) error {
	from, to, name := m.from, m.to, filepath.Base(m.entry.NewPath)
	if reverse {
		from, to, name = to, from, filepath.Base(m.entry.OldPath)
	}
	return renameWindowsPinnedFile(m.file, from, to, name)
}

func renameWindowsPinnedFile(file, from, to *os.File, name string) error {
	a, err := from.Stat()
	if err != nil {
		return err
	}
	b, err := to.Stat()
	if err != nil {
		return err
	}
	utf16Name, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	// FILE_RENAME_INFORMATION's trailing UTF-16 name is relative to a
	// retained directory. Replace stays false in both directions.
	type renameInfo struct {
		Replace uint32
		Root    windows.Handle
		Length  uint32
		Name    uint16
	}
	data := make([]byte, unsafe.Sizeof(renameInfo{})+uintptr(len(utf16Name))*2)
	info := (*renameInfo)(unsafe.Pointer(&data[0]))
	if !os.SameFile(a, b) {
		info.Root = windows.Handle(to.Fd())
	}
	info.Length = uint32((len(utf16Name) - 1) * 2)
	copy(unsafe.Slice(&info.Name, len(utf16Name)), utf16Name)
	err = windows.NtSetInformationFile(windows.Handle(file.Fd()), &windows.IO_STATUS_BLOCK{},
		&data[0], uint32(len(data)), windows.FileRenameInformation)
	if status, ok := err.(windows.NTStatus); ok {
		code := status.Errno()
		if code == windows.ERROR_ALREADY_EXISTS || code == windows.ERROR_FILE_EXISTS {
			return errors.Join(store.ErrMoveCollision, syscall.EEXIST)
		}
		return code
	}
	return err
}
