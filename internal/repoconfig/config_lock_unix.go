//go:build !windows

package repoconfig

import (
	"os"

	"golang.org/x/sys/unix"
)

func lockConfigFile(file *os.File) (func() error, error) {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX); err != nil {
		return nil, err
	}
	return func() error { return unix.Flock(int(file.Fd()), unix.LOCK_UN) }, nil
}

func replaceConfigFile(source, destination string) error {
	return os.Rename(source, destination)
}
