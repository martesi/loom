package service

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"loom/internal/store"
)

func TestWindowsInspectorMoveLeavesLockedSourceUntouched(t *testing.T) {
	root, repo, id, source, identity := moveFixture(t)
	name, err := windows.UTF16PtrFromString(source)
	if err != nil {
		t.Fatal(err)
	}
	locked, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(locked) })
	if path, err := moveInspectorFixture(t, root, id, source, identity, "Album/moved.png"); err == nil || path != "" {
		t.Fatalf("move of locked source = %q, %v", path, err)
	}
	if path, err := repo.GetFilePath(id); err != nil || path != source || store.MoveFileIdentity(root, source) != identity {
		t.Fatalf("move lost the locked catalog entry or file: %q, %v", path, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "Album", "moved.png")); !os.IsNotExist(err) {
		t.Fatalf("locked move created a file: %v", err)
	}
}
