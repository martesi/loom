//go:build windows

package nativeui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestAssetsCancellationWindowsShortLongPathAliasReachesRealGatedLoad(t *testing.T) {
	isolateConfigDir(t)
	canonicalPath, expiredPath := disposableCancellationRepository(t, "cancellation %TEMP% repository")
	shortPath, available, reason, err := windowsShortRepositoryPath(canonicalPath)
	if err != nil {
		t.Fatalf("get Windows short path for fixture %q: %v", canonicalPath, err)
	}
	if !available {
		t.Skipf("Windows short-path alias unavailable: %s", reason)
	}
	assertRepositoryPathSameFile(t, canonicalPath, shortPath)
	assertCanonicalRepositoryAliasReachesRealGatedLoad(t, canonicalPath, expiredPath, shortPath)
}

func windowsShortRepositoryPath(path string) (alias string, available bool, unavailableReason string, err error) {
	longPath, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", false, "", fmt.Errorf("encode long path: %w", err)
	}
	buffer := make([]uint16, 32768)
	length, err := windows.GetShortPathName(longPath, &buffer[0], uint32(len(buffer)))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
			return "", false, "the fixture volume does not provide short-path aliases", nil
		}
		return "", false, "", fmt.Errorf("GetShortPathName: %w", err)
	}
	if length == 0 || length >= uint32(len(buffer)) {
		return "", false, "", fmt.Errorf("GetShortPathName returned invalid length %d", length)
	}
	alias = windows.UTF16ToString(buffer[:length])
	if strings.EqualFold(filepath.Clean(alias), filepath.Clean(path)) {
		return alias, false, "8.3 short names are disabled or no distinct alias exists for the fixture", nil
	}
	return alias, true, "", nil
}
