//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecureDirectoryRejectsSymlinkAncestors(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := openSecureDirectory(filepath.Join(link, "child")); err == nil {
		t.Fatal("directory traversal followed a symlink ancestor")
	}
}

func TestSecureDirectoryDescriptorSurvivesParentPathReplacement(t *testing.T) {
	root := t.TempDir()
	parentPath := filepath.Join(root, "parent")
	movedPath := filepath.Join(root, "parent-moved")
	outside := t.TempDir()
	if err := os.Mkdir(parentPath, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := openSecureDirectory(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := os.Rename(parentPath, movedPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, parentPath); err != nil {
		t.Fatal(err)
	}
	if err := dir.writeFile("anchored.txt", []byte("inside opened directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(movedPath, "anchored.txt")); err != nil {
		t.Fatalf("descriptor did not remain anchored to the opened directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "anchored.txt")); !os.IsNotExist(err) {
		t.Fatalf("write escaped through replaced parent symlink: %v", err)
	}
}

func TestSnapshotCleanupDoesNotFollowReplacedOutputSymlink(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "private-output-parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	marker := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(parent, "snapshot")
	output, err := createSnapshotDirectory(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := output.dir.Close(); err != nil {
		t.Fatal(err)
	}
	ownedPath := filepath.Join(parent, "snapshot-owned")
	if err := os.Rename(outputPath, ownedPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, outputPath); err != nil {
		t.Fatal(err)
	}
	if err := output.Cleanup(); err == nil {
		t.Fatal("cleanup accepted a symlink substituted for the output directory")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("cleanup followed the substituted symlink and removed outside content: %v", err)
	}
	if err := os.Remove(outputPath); err != nil {
		t.Fatal(err)
	}
	if err := removeSecureDirectory(ownedPath); err != nil {
		t.Fatal(err)
	}
}
