//go:build unix

package service

import (
	"os"

	"golang.org/x/sys/unix"
)

func openNativeSourceDescriptor(root *os.Root, relative string) (*os.File, error) {
	// A FIFO can replace the checked regular entry before Open. Do not wait
	// for its writer; the caller rejects the opened nonregular descriptor.
	return root.OpenFile(relative, os.O_RDONLY|unix.O_NONBLOCK, 0)
}
