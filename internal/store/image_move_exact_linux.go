package store

import "golang.org/x/sys/unix"

func renameMoveEntryAt(from int, fromName string, to int, toName string) error {
	return unix.Renameat2(from, fromName, to, toName, unix.RENAME_NOREPLACE)
}
