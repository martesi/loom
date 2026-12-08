//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly && !solaris && !windows

package store

import "os"

func fileIdentityAt(string, os.FileInfo) string { return "" }

func rootFileIdentity(_ *os.Root, _ string, info os.FileInfo) string {
	return fileIdentityAt("", info)
}
