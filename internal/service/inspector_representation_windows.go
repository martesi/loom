//go:build windows

package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"loom/internal/store"
)

// Windows no-delete-share directory handles prevent a checked parent from
// being renamed or replaced before the leaf handles are moved.
type inspectorRepresentation struct {
	repoPath        string
	entry           inspectorRepresentationStep
	held            []*os.File
	parent, stash   *os.File
	prior, incoming *os.File
	stageAtStash    bool
	ownStage        bool
}

func (m *inspectorRepresentation) Close() {
	if m.incoming != nil {
		if m.stageAtStash {
			// Delete the same staged file, not a later directory entry.
			deleteFile := byte(1)
			_ = windows.NtSetInformationFile(windows.Handle(m.incoming.Fd()),
				&windows.IO_STATUS_BLOCK{}, &deleteFile, 1, windows.FileDispositionInformation)
		}
		_ = m.incoming.Close()
	}
	if m.prior != nil {
		_ = m.prior.Close()
	}
	for i := len(m.held) - 1; i >= 0; i-- {
		_ = m.held[i].Close()
	}
}

func openInspectorRepresentation(repoPath string, s inspectorRepresentationStep, initialize bool) (_ *inspectorRepresentation, err error) {
	if s.ID <= 0 || s.BeforeHash == "" || s.IncomingHash == "" || s.BeforeIdentity == "" || filepath.Dir(s.Before) != filepath.Dir(s.After) {
		return nil, ErrStaleImagePath
	}
	for _, path := range []string{s.Before, s.After} {
		if clean, err := store.MovePath(path); err != nil || clean != path {
			return nil, ErrStaleImagePath
		}
	}
	for _, name := range []string{s.Incoming, s.Outgoing} {
		if filepath.Base(name) != name || strings.ContainsAny(name, `:\/`) ||
			!strings.HasPrefix(name, "representation-") || !store.IsMediaFile(name) {
			return nil, ErrStaleImagePath
		}
	}
	root, err := openWindowsMoveRoot(repoPath)
	if err != nil {
		return nil, err
	}
	m := &inspectorRepresentation{repoPath: repoPath, entry: s, held: []*os.File{root}}
	defer func() {
		if err != nil {
			m.Close()
		}
	}()
	m.parent, err = m.pinDirectory(filepath.Dir(s.Before), false)
	if err != nil {
		return nil, errors.Join(ErrStaleImagePath, err)
	}
	m.stash, err = m.pinDirectory(inspectorRepresentationStash(s.ID), initialize)
	if err != nil {
		return nil, err
	}
	m.prior, err = openWindowsRepresentationFile(m.parent, filepath.Base(s.Before))
	if err != nil {
		return nil, errors.Join(ErrStaleImagePath, err)
	}
	return m, nil
}

func (m *inspectorRepresentation) pinDirectory(relative string, create bool) (*os.File, error) {
	dir := m.held[0]
	if relative == "." {
		return dir, nil
	}
	path := m.repoPath
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		const access = windows.FILE_READ_ATTRIBUTES | windows.FILE_TRAVERSE
		const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
		disposition := uint32(windows.FILE_OPEN)
		if create {
			disposition = windows.FILE_OPEN_IF
		}
		next, err := openWindowsPinnedComponent(dir, part, true, access, share, 0, disposition)
		if err != nil {
			return nil, err
		}
		m.held = append(m.held, next)
		if !moveDirectoryMatches(next, path) {
			return nil, ErrStaleImagePath
		}
		dir = next
	}
	return dir, nil
}

func openWindowsRepresentationFile(parent *os.File, name string) (*os.File, error) {
	const access = windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_DATA
	return openWindowsPreviewComponent(parent, name, false, access, windows.FILE_SHARE_READ, 1)
}

func representationIdentity(file *os.File) (string, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return "", err
	}
	return fmt.Sprintf("%08x:%08x%08x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}

func (m *inspectorRepresentation) stage(data io.Reader) error {
	const access = windows.DELETE | windows.FILE_READ_ATTRIBUTES | windows.FILE_READ_DATA | windows.FILE_WRITE_DATA
	file, err := openWindowsPinnedComponent(m.stash, m.entry.Incoming, false, access, windows.FILE_SHARE_READ, 1, windows.FILE_CREATE)
	if err != nil {
		return err
	}
	m.incoming, m.stageAtStash, m.ownStage = file, true, true
	m.entry.IncomingIdentity, err = representationIdentity(file)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	_, err = file.Seek(0, io.SeekStart)
	return err
}

func (m *inspectorRepresentation) rename(reverse bool) error {
	s := m.entry
	if reverse {
		if err := renameWindowsPinnedFile(m.incoming, m.parent, m.stash, s.Incoming); err != nil {
			return err
		}
		return renameWindowsPinnedFile(m.prior, m.stash, m.parent, filepath.Base(s.Before))
	}
	if err := renameWindowsPinnedFile(m.prior, m.parent, m.stash, s.Outgoing); err != nil {
		return err
	}
	if err := renameWindowsPinnedFile(m.incoming, m.stash, m.parent, filepath.Base(s.After)); err != nil {
		if restoreErr := renameWindowsPinnedFile(m.prior, m.stash, m.parent, filepath.Base(s.Before)); restoreErr != nil {
			return errors.Join(store.ErrMoveUnconfirmed, err, restoreErr)
		}
		return err
	}
	m.stageAtStash = false
	return nil
}

func (m *inspectorRepresentation) openIncoming() (err error) {
	m.incoming, err = openWindowsRepresentationFile(m.stash, m.entry.Incoming)
	return err
}
