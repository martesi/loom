package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateDirectoryRejectsReplacedMountedParent(t *testing.T) {
	root := t.TempDir()
	mounted := filepath.Join(root, "Album")
	old := filepath.Join(root, "Old album")
	if err := os.Mkdir(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	pin, err := OpenMountedDirectory(root, "Album")
	if err != nil {
		t.Fatal(err)
	}
	defer pin.Close()
	if err := os.Rename(mounted, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CreateDirectoryInMountedParent(root, "Album", "Child", pin); !errors.Is(err, ErrDirectoryParentChanged) {
		t.Fatalf("expected a replaced-parent error, got %v", err)
	}
	for _, parent := range []string{mounted, old} {
		if _, err := os.Stat(filepath.Join(parent, "Child")); !os.IsNotExist(err) {
			t.Fatalf("rejected create wrote a child: %v", err)
		}
	}
}
