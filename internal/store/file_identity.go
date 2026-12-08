package store

import "os"

// FileIdentityAt returns a stable identity for a regular file or symlink at path. It
// returns an empty string when the current platform cannot prove identity.
func FileIdentityAt(path string, info os.FileInfo) string {
	if info == nil || (!info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0) {
		return ""
	}
	return fileIdentityAt(path, info)
}

// RootFileIdentity verifies identity from a single entry in an open directory.
func RootFileIdentity(parent *os.Root, name string, info os.FileInfo) string {
	if info == nil || (!info.IsDir() && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0) {
		return ""
	}
	return rootFileIdentity(parent, name, info)
}
