//go:build windows

package nativeui

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func createRepositoryPathAlias(target, alias string) error {
	symlinkErr := os.Symlink(target, alias)
	if symlinkErr == nil {
		return nil
	}
	unsupported := errors.Is(symlinkErr, errors.ErrUnsupported) ||
		errors.Is(symlinkErr, windows.ERROR_NOT_SUPPORTED) ||
		errors.Is(symlinkErr, windows.ERROR_INVALID_FUNCTION)
	policyRestricted := os.IsPermission(symlinkErr) || errors.Is(symlinkErr, windows.ERROR_PRIVILEGE_NOT_HELD)
	return classifyRepositoryPathAliasFailure(alias, symlinkErr, unsupported, policyRestricted)
}
