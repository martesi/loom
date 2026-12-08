package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMoveFilesWithoutReplaceCompensatesCompletedMoves(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.png")
	firstTarget := filepath.Join(root, ".loom", "trash", "first.png")
	missing := filepath.Join(root, "missing.png")
	secondTarget := filepath.Join(root, ".loom", "trash", "missing.png")
	if err := os.WriteFile(first, []byte("original bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := MoveFilesWithoutReplace([]FileMove{
		{Source: first, Destination: firstTarget},
		{Source: missing, Destination: secondTarget},
	})
	if err == nil {
		t.Fatal("batch move unexpectedly succeeded")
	}
	if got, readErr := os.ReadFile(first); readErr != nil || string(got) != "original bytes" {
		t.Fatalf("first source after compensation = %q err=%v", got, readErr)
	}
	if _, err := os.Lstat(firstTarget); !os.IsNotExist(err) {
		t.Fatalf("compensation left moved destination: %v", err)
	}
}

func TestMoveFilesWithoutReplaceNeverOverwritesDestination(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.png")
	destination := filepath.Join(root, "destination.png")
	if err := os.WriteFile(source, []byte("source bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("external bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := MoveFilesWithoutReplace([]FileMove{{Source: source, Destination: destination}})
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("destination conflict error = %v, want os.ErrExist", err)
	}
	for path, want := range map[string]string{source: "source bytes", destination: "external bytes"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Errorf("%q = %q err=%v, want %q", path, got, err, want)
		}
	}
}

func TestRollbackLeavesExternalReplacementUntouched(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.png")
	destination := filepath.Join(root, "destination.png")
	heldOriginal := filepath.Join(root, "held-original.png")
	if err := os.WriteFile(source, []byte("batch bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	moves := []FileMove{{Source: source, Destination: destination}}
	if err := MoveFilesWithoutReplace(moves); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(destination, heldOriginal); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(heldOriginal)
	if err != nil {
		t.Fatal(err)
	}
	// Identical size and mtime do not make a replacement the same file.
	if err := os.WriteFile(destination, []byte("other bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(destination, original.ModTime(), original.ModTime()); err != nil {
		t.Fatal(err)
	}
	err = RollbackFileMoves(moves)
	if err == nil || !strings.Contains(err.Error(), "file was replaced") {
		t.Fatalf("rollback error = %v, want replacement refusal", err)
	}
	for path, want := range map[string]string{
		destination:  "other bytes",
		heldOriginal: "batch bytes",
	} {
		got, readErr := os.ReadFile(path)
		if readErr != nil || string(got) != want {
			t.Errorf("%q = %q err=%v, want %q", path, got, readErr, want)
		}
	}
	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Fatalf("rollback moved replacement to source: %v", err)
	}
}

func TestMoveFilesWithoutReplacePreservesIdentityAcrossRenameAndRollback(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.png")
	destination := filepath.Join(root, ".loom", "trash", "source.png")
	const content = "original bytes"
	if err := os.WriteFile(source, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	// Record the original ID from an open handle, independently of the
	// move implementation. Close it so Windows permits renaming the entry.
	original, statErr := file.Stat()
	if err := errors.Join(statErr, file.Close()); err != nil {
		t.Fatal(err)
	}
	assertOriginalAt := func(wantPath, absentPath string) {
		t.Helper()
		current, err := os.Lstat(wantPath)
		if err != nil || !os.SameFile(original, current) {
			t.Fatalf("original identity missing at %q: %v", wantPath, err)
		}
		if got, err := os.ReadFile(wantPath); err != nil || string(got) != content {
			t.Fatalf("file at %q = %q, %v", wantPath, got, err)
		}
		if _, err := os.Lstat(absentPath); !os.IsNotExist(err) {
			t.Fatalf("previous path %q still exists: %v", absentPath, err)
		}
	}
	moves := []FileMove{{Source: source, Destination: destination}}
	if err := MoveFilesWithoutReplace(moves); err != nil {
		t.Fatal(err)
	}
	assertOriginalAt(destination, source)
	if err := RollbackFileMoves(moves); err != nil {
		t.Fatal(err)
	}
	assertOriginalAt(source, destination)
}
