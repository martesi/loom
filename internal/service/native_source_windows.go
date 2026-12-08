package service

import "os"

func openNativeSourceDescriptor(root *os.Root, relative string) (*os.File, error) {
	// Windows pipes live in a separate namespace, not as repository entries.
	// os.Root keeps device names and reparse targets outside the root out.
	return root.Open(relative)
}
