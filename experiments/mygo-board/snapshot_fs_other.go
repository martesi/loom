//go:build !linux

package main

import (
	"errors"
	"fmt"
)

var errSecureSnapshotFSUnavailable = errors.New("secure snapshot staging is supported only on Linux")

type secureDirectory struct{}
type snapshotOutput struct{ path string }

func openSecureDirectory(string) (*secureDirectory, error) {
	return nil, errSecureSnapshotFSUnavailable
}
func (*secureDirectory) writeFile(string, []byte, uint32) error {
	return errSecureSnapshotFSUnavailable
}
func (*secureDirectory) readFile(string, int64) ([]byte, error) {
	return nil, errSecureSnapshotFSUnavailable
}
func (*secureDirectory) readNames() ([]string, error)     { return nil, errSecureSnapshotFSUnavailable }
func (*secureDirectory) Close() error                     { return nil }
func readRegularNoSymlinks(string, int64) ([]byte, error) { return nil, errSecureSnapshotFSUnavailable }
func removeSecureDirectory(string) error                  { return errSecureSnapshotFSUnavailable }
func createSnapshotDirectory(string) (*snapshotOutput, error) {
	return nil, errSecureSnapshotFSUnavailable
}
func (*snapshotOutput) WriteFile(string, []byte, uint32) error { return errSecureSnapshotFSUnavailable }
func (*snapshotOutput) Cleanup() error                         { return nil }
func (*snapshotOutput) Close() error                           { return nil }
func validateAbsoluteCleanPath(string) error                   { return errSecureSnapshotFSUnavailable }
func validateLeaf(name string) error {
	return fmt.Errorf("%w: unsupported path component %q", errSecureSnapshotFSUnavailable, name)
}
