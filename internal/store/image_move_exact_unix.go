//go:build linux || darwin

package store

import "os"

func renameMoveEntry(from *os.Root, fromName string, to *os.Root, toName, identity string) error {
	source, err := from.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := to.Open(".")
	if err != nil {
		return err
	}
	defer target.Close()
	if moveIdentity(from, fromName) != identity {
		return ErrMoveSourceChanged
	}
	return renameMoveEntryAt(int(source.Fd()), fromName, int(target.Fd()), toName)
}
