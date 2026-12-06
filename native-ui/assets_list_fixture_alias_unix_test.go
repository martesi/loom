//go:build !windows

package nativeui

import "os"

func createRepositoryPathAlias(target, alias string) error {
	return os.Symlink(target, alias)
}
