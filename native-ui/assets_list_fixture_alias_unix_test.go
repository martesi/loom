//go:build !windows

package nativeui

import (
	"errors"
	"fmt"
	"os"
)

func createRepositoryPathAlias(target, alias string) error {
	if err := os.Symlink(target, alias); err != nil {
		if errors.Is(err, errors.ErrUnsupported) || os.IsPermission(err) {
			return fmt.Errorf("%w: create directory symlink: %v", errRepositoryPathAliasUnavailable, err)
		}
		return fmt.Errorf("create directory symlink: %w", err)
	}
	return nil
}
