//go:build !windows

package nativeui

import (
	"errors"
	"os"
)

func createRepositoryPathAlias(target, alias string) error {
	if err := os.Symlink(target, alias); err != nil {
		return classifyRepositoryPathAliasFailure(alias, err, errors.Is(err, errors.ErrUnsupported), os.IsPermission(err))
	}
	return nil
}
