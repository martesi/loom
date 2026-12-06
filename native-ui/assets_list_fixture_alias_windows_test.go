//go:build windows

package nativeui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func createRepositoryPathAlias(target, alias string) error {
	symlinkErr := os.Symlink(target, alias)
	if symlinkErr == nil {
		return nil
	}
	if !windowsAliasCapabilityError(symlinkErr) {
		return fmt.Errorf("create directory symlink: %w", symlinkErr)
	}

	supportsReparsePoints, err := windowsVolumeSupportsReparsePoints(alias)
	if err != nil {
		return fmt.Errorf("check junction support after symlink failure %v: %w", symlinkErr, err)
	}
	if !supportsReparsePoints {
		return fmt.Errorf("%w: fixture volume does not support reparse points (symlink creation: %v)", errRepositoryPathAliasUnavailable, symlinkErr)
	}

	output, junctionErr := exec.Command("cmd", "/c", "mklink", "/J", alias, target).CombinedOutput()
	if junctionErr != nil {
		return fmt.Errorf("create junction after symlink failure %v: %w (%s)", symlinkErr, junctionErr, output)
	}
	return nil
}

func windowsAliasCapabilityError(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, os.ErrPermission) ||
		errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) ||
		errors.Is(err, windows.ERROR_NOT_SUPPORTED) ||
		errors.Is(err, windows.ERROR_INVALID_FUNCTION)
}

func windowsVolumeSupportsReparsePoints(path string) (bool, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return false, fmt.Errorf("resolve alias path: %w", err)
	}
	volumeRoot := filepath.VolumeName(absolute)
	if volumeRoot == "" {
		return false, fmt.Errorf("path %q has no Windows volume", absolute)
	}
	if !strings.HasSuffix(volumeRoot, string(filepath.Separator)) {
		volumeRoot += string(filepath.Separator)
	}
	root, err := windows.UTF16PtrFromString(volumeRoot)
	if err != nil {
		return false, fmt.Errorf("encode volume root %q: %w", volumeRoot, err)
	}
	var flags uint32
	if err := windows.GetVolumeInformation(root, nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return false, fmt.Errorf("read volume capabilities for %q: %w", volumeRoot, err)
	}
	return flags&windows.FILE_SUPPORTS_REPARSE_POINTS != 0, nil
}
