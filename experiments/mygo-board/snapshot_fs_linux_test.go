//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotInputPathsRejectSymlinksAndTraversal(t *testing.T) {
	root := t.TempDir()
	imagePath := filepath.Join(root, "linked.png")
	if err := os.Symlink(filepath.Join(root, "missing.png"), imagePath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, _, _, err := sanitizedPNG(imagePath); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink source error=%v", err)
	}
	traversal := root + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "outside"
	if _, err := createSnapshotDirectory(traversal); err == nil {
		t.Fatal("output traversal path was accepted")
	}
}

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

func TestClosingStagedOutputDoesNotDeleteReplacedDirectories(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "private-output-parent")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(parent, "snapshot")
	output, err := createSnapshotDirectory(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	originalNested := filepath.Join(outputPath, "nested")
	if err := os.Mkdir(originalNested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(originalNested, "keep.txt"), []byte("keep original"), 0o600); err != nil {
		t.Fatal(err)
	}
	ownedNested := filepath.Join(outputPath, "nested-owned")
	if err := os.Rename(originalNested, ownedNested); err != nil {
		t.Fatal(err)
	}
	replacementNested := filepath.Join(outputPath, "nested")
	if err := os.Mkdir(replacementNested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(replacementNested, "keep.txt"), []byte("keep replacement"), 0o600); err != nil {
		t.Fatal(err)
	}

	ownedPath := filepath.Join(parent, "snapshot-owned")
	if err := os.Rename(outputPath, ownedPath); err != nil {
		t.Fatal(err)
	}
	replacementPath := filepath.Join(parent, "snapshot")
	if err := os.Mkdir(replacementPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(replacementPath, "keep.txt"), []byte("keep output replacement"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(ownedPath, "nested-owned", "keep.txt"),
		filepath.Join(ownedPath, "nested", "keep.txt"),
		filepath.Join(replacementPath, "keep.txt"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("closing output unexpectedly removed %q: %v", path, err)
		}
	}
}
