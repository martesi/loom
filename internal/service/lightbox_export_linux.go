package service

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

func publishLightboxExport(file, parent *os.File, leaf string) error {
	// Link the opened object, not the temporary name. The proc fd mount is
	// part of the same trusted local kernel boundary as preview reads.
	proc, err := unix.Open("/proc/self/fd", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(proc)
	var fs unix.Statfs_t
	if err := unix.Fstatfs(proc, &fs); err != nil {
		return err
	}
	if fs.Type != unix.PROC_SUPER_MAGIC {
		return ErrLightboxExportPath
	}
	return unix.Linkat(proc, strconv.FormatUint(uint64(file.Fd()), 10), int(parent.Fd()), leaf, unix.AT_SYMLINK_FOLLOW)
}
