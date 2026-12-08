package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateDirectoryRejectsOutsideParentSymlink(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	mounted := filepath.Join(root, "Album")
	if err := os.Mkdir(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	pin, err := OpenMountedDirectory(root, "Album")
	if err != nil {
		t.Fatal(err)
	}
	defer pin.Close()
	if err := os.Rename(mounted, filepath.Join(root, "Old album")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, mounted); err != nil {
		t.Fatal(err)
	}
	if err := CreateDirectoryInMountedParent(root, "Album", "Child", pin); !errors.Is(err, ErrDirectoryParentChanged) {
		t.Fatalf("expected a mounted-parent error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "Child")); !os.IsNotExist(err) {
		t.Fatalf("rejected create wrote outside the repository: %v", err)
	}
}

func TestCreateDirectoryRejectsDeletedAndRecreatedParent(t *testing.T) {
	root := t.TempDir()
	mounted := filepath.Join(root, "Album")
	if err := os.Mkdir(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	pin, err := OpenMountedDirectory(root, "Album")
	if err != nil {
		t.Fatal(err)
	}
	defer pin.Close()
	if err := os.Remove(mounted); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mounted, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CreateDirectoryInMountedParent(root, "Album", "Child", pin); !errors.Is(err, ErrDirectoryParentChanged) {
		t.Fatalf("expected a stale mount error after removal and recreation, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(mounted, "Child")); !os.IsNotExist(err) {
		t.Fatalf("rejected create wrote to the recreated parent: %v", err)
	}
}
