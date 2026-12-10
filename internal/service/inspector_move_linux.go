package service

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"

	"loom/internal/store"
)

func openInspectorMove(repoPath string, entry inspectorMoveStep) (*InspectorMove, error) {
	if entry.Identity == "" || entry.OldPath == entry.NewPath {
		return nil, store.ErrMoveSourceChanged
	}
	move := &InspectorMove{repoPath: repoPath, entry: entry}
	if err := move.linuxMove(entry.OldPath, entry.NewPath, false); err != nil {
		return nil, err
	}
	return move, nil
}

func (m *InspectorMove) rename(reverse bool) error {
	from, to := m.entry.OldPath, m.entry.NewPath
	if reverse {
		from, to = to, from
	}
	return m.linuxMove(from, to, true)
}

func (m *InspectorMove) linuxMove(source, target string, apply bool) error {
	root, err := os.OpenRoot(m.repoPath)
	if err != nil {
		return err
	}
	defer root.Close()
	from, fromName, err := store.OpenMoveParent(root, source)
	if err != nil {
		return errors.Join(store.ErrMoveSourceChanged, err)
	}
	defer from.Close()
	to, toName, err := store.OpenMoveParent(root, target)
	if err != nil {
		return errors.Join(store.ErrInvalidMovePath, err)
	}
	defer to.Close()

	info, err := from.Lstat(fromName)
	if err != nil || !info.Mode().IsRegular() || store.RootFileIdentity(from, fromName, info) != m.entry.Identity {
		return errors.Join(store.ErrMoveSourceChanged, err)
	}
	if !apply {
		return nil
	}
	fromDir, err := from.Open(".")
	if err != nil {
		return err
	}
	defer fromDir.Close()
	toDir, err := to.Open(".")
	if err != nil {
		return err
	}
	defer toDir.Close()
	// Linux renames a directory entry by name, not the inode checked above.
	// The destination cannot be overwritten, including during undo.
	err = unix.Renameat2(int(fromDir.Fd()), fromName, int(toDir.Fd()), toName, unix.RENAME_NOREPLACE)
	if errors.Is(err, os.ErrExist) {
		return errors.Join(store.ErrMoveCollision, err)
	}
	return err
}
