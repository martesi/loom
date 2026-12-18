//go:build linux

package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"loom/internal/store"
)

type inspectorRepresentation struct {
	repoPath               string
	entry                  inspectorRepresentationStep
	parent, stash          *os.Root
	prior, incoming        *os.File
	stageAtStash, ownStage bool
}

func openInspectorRepresentation(repoPath string, s inspectorRepresentationStep, initialize bool) (_ *inspectorRepresentation, err error) {
	if s.ID <= 0 || s.BeforeHash == "" || s.IncomingHash == "" || s.BeforeIdentity == "" || filepath.Dir(s.Before) != filepath.Dir(s.After) {
		return nil, ErrStaleImagePath
	}
	for _, path := range []string{s.Before, s.After} {
		if !filepath.IsLocal(path) || filepath.Clean(path) != path || exportPrivatePath(path) ||
			!store.IsMediaFile(path) || store.IsVideoFile(path) {
			return nil, ErrStaleImagePath
		}
	}
	for _, name := range []string{s.Incoming, s.Outgoing} {
		if filepath.Base(name) != name || !strings.HasPrefix(name, "representation-") ||
			!store.IsMediaFile(name) || store.IsVideoFile(name) {
			return nil, ErrStaleImagePath
		}
	}
	root, err := os.OpenRoot(repoPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	m := &inspectorRepresentation{repoPath: repoPath, entry: s}
	defer func() {
		if err != nil {
			m.Close()
		}
	}()
	m.parent, err = openExportDirectory(root, filepath.Dir(s.Before))
	if err != nil {
		return nil, errors.Join(ErrStaleImagePath, err)
	}
	m.stash, err = openPlainDirectory(root, inspectorRepresentationStash(s.ID), initialize)
	if err != nil {
		return nil, err
	}
	m.prior, _, err = openRegularNativeSource(m.parent, filepath.Base(s.Before))
	if err != nil {
		return nil, errors.Join(ErrStaleImagePath, err)
	}
	return m, nil
}

func (m *inspectorRepresentation) Close() {
	if m.incoming != nil {
		if m.stageAtStash {
			if info, err := m.incoming.Stat(); err == nil {
				_ = removeExportEntry(m.stash, m.entry.Incoming, info)
			}
		}
		_ = m.incoming.Close()
	}
	if m.prior != nil {
		_ = m.prior.Close()
	}
	if m.stash != nil {
		_ = m.stash.Close()
	}
	if m.parent != nil {
		_ = m.parent.Close()
	}
}

func representationIdentity(file *os.File) (string, error) {
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	return store.FileIdentityAt("", info), nil
}

func (m *inspectorRepresentation) stage(data io.Reader) error {
	file, err := m.stash.OpenFile(m.entry.Incoming, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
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
	_, err = file.Seek(0, 0)
	return err
}

func (m *inspectorRepresentation) openIncoming() (err error) {
	m.incoming, _, err = openRegularNativeSource(m.stash, m.entry.Incoming)
	return err
}

// Keep the normal Linux rename semantics. A name can still change after this
// check, but RENAME_NOREPLACE prevents overwriting an occupied destination.
func renameLinuxRepresentation(file *os.File, from *os.Root, source string, to *os.Root, target string) error {
	src, err := from.Open(".")
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := to.Open(".")
	if err != nil {
		return err
	}
	defer dst.Close()
	current, err := from.Lstat(source)
	wanted, statErr := file.Stat()
	if err != nil || statErr != nil || !os.SameFile(current, wanted) {
		return errors.Join(ErrStaleImagePath, err, statErr)
	}
	err = unix.Renameat2(int(src.Fd()), source, int(dst.Fd()), target, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EEXIST) {
		return store.ErrMoveCollision
	}
	return err
}

func (m *inspectorRepresentation) rename(reverse bool) error {
	s := m.entry
	before, after := filepath.Base(s.Before), filepath.Base(s.After)
	if reverse {
		if err := renameLinuxRepresentation(m.incoming, m.parent, after, m.stash, s.Incoming); err != nil {
			return err
		}
		return renameLinuxRepresentation(m.prior, m.stash, s.Outgoing, m.parent, before)
	}
	if err := renameLinuxRepresentation(m.prior, m.parent, before, m.stash, s.Outgoing); err != nil {
		return err
	}
	if err := renameLinuxRepresentation(m.incoming, m.stash, s.Incoming, m.parent, after); err != nil {
		if restoreErr := renameLinuxRepresentation(m.prior, m.stash, s.Outgoing, m.parent, before); restoreErr != nil {
			return errors.Join(store.ErrMoveUnconfirmed, err, restoreErr)
		}
		return err
	}
	m.stageAtStash = false
	return nil
}
