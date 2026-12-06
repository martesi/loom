package nativeui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"loom/internal/repoapp"
)

func TestLandingRecentWindowsLongShortPathCanonicalIdentity(t *testing.T) {
	isolateConfigDir(t)
	longPath := filepath.Join(t.TempDir(), "Synthetic Recent Repository With Long Name")
	if err := os.MkdirAll(longPath, 0o755); err != nil {
		t.Fatal(err)
	}
	longPath, err := filepath.EvalSymlinks(longPath)
	if err != nil {
		t.Fatalf("resolve long repository path: %v", err)
	}
	longPathPointer, err := windows.UTF16PtrFromString(longPath)
	if err != nil {
		t.Fatalf("convert long repository path: %v", err)
	}
	shortBuffer := make([]uint16, 32768)
	shortLength, err := windows.GetShortPathName(longPathPointer, &shortBuffer[0], uint32(len(shortBuffer)))
	if err != nil || shortLength == 0 || int(shortLength) >= len(shortBuffer) {
		t.Skipf("8.3 short paths are unavailable on this volume: length=%d error=%v", shortLength, err)
	}
	shortPath := windows.UTF16ToString(shortBuffer[:shortLength])
	if strings.EqualFold(filepath.Clean(shortPath), filepath.Clean(longPath)) {
		t.Skip("8.3 short paths are disabled on this volume")
	}
	longInfo, longErr := os.Stat(longPath)
	shortInfo, shortErr := os.Stat(shortPath)
	if longErr != nil || shortErr != nil || !os.SameFile(longInfo, shortInfo) {
		t.Fatalf("long and short aliases do not identify the same directory: longErr=%v shortErr=%v", longErr, shortErr)
	}

	longRepository, err := repoapp.New(nil).Open(longPath)
	if err != nil {
		t.Fatalf("open repository through long path: %v", err)
	}
	shortRepository, err := repoapp.New(nil).Open(shortPath)
	if err != nil {
		t.Fatalf("open repository through short path: %v", err)
	}
	recent, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatalf("list recent repository opened through both aliases: %v", err)
	}
	if longRepository.Path != shortRepository.Path || len(recent) != 1 || recent[0].Path != longRepository.Path {
		t.Fatalf("long/short canonical identity: long=%q short=%q recent=%#v", longRepository.Path, shortRepository.Path, recent)
	}
}
