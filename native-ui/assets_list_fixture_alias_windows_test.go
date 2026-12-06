//go:build windows

package nativeui

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func createRepositoryPathAlias(target, alias string) error {
	symlinkErr := os.Symlink(target, alias)
	if symlinkErr == nil {
		return nil
	}
	return classifyRepositoryPathAliasFailure(symlinkErr)
}

func classifyRepositoryPathAliasFailure(err error) error {
	unsupported := errors.Is(err, errors.ErrUnsupported) ||
		errors.Is(err, windows.ERROR_NOT_SUPPORTED) ||
		errors.Is(err, windows.ERROR_INVALID_FUNCTION) ||
		errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD)
	if unsupported {
		return fmt.Errorf("%w: create directory symlink: %w", errRepositoryPathAliasUnavailable, err)
	}
	return fmt.Errorf("create directory symlink: %w", err)
}

func TestWindowsRepositoryPathAliasClassifierSyntheticUnsupportedAndPrivilege(t *testing.T) {
	// Synthetic: these OS errors are difficult to produce deterministically in
	// a hosted test environment. Real destination/path errors use os.Symlink.
	for _, cause := range []error{
		errors.ErrUnsupported,
		windows.ERROR_NOT_SUPPORTED,
		windows.ERROR_INVALID_FUNCTION,
		windows.ERROR_PRIVILEGE_NOT_HELD,
	} {
		classified := classifyRepositoryPathAliasFailure(cause)
		if !errors.Is(classified, errRepositoryPathAliasUnavailable) || !errors.Is(classified, cause) {
			t.Errorf("synthetic Windows symlink error %v classified as %v, want unavailable with original cause", cause, classified)
		}
	}
}

func TestWindowsRepositoryPathAliasClassifierSyntheticAccessDeniedRemainsFailure(t *testing.T) {
	// Synthetic: ACCESS_DENIED is intentionally not treated as privilege-not-held.
	cause := windows.ERROR_ACCESS_DENIED
	classified := classifyRepositoryPathAliasFailure(cause)
	if errors.Is(classified, errRepositoryPathAliasUnavailable) || !errors.Is(classified, cause) {
		t.Fatalf("synthetic Windows ACCESS_DENIED = %v, want a wrapped non-skippable failure", classified)
	}
}
