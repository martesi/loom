//go:build windows

package service

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsInspectorReplacementPinsFileAndParents(t *testing.T) {
	repo := t.TempDir()
	parent := filepath.Join(repo, "images")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(parent, "before.png")
	data := []byte("original bytes")
	if err := os.WriteFile(active, data, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := inspectorRepresentationStep{
		ID: 1, Before: filepath.Join("images", "before.png"), After: filepath.Join("images", "after.webp"),
		Outgoing: "representation-original.png", Incoming: "representation-next.webp",
		BeforeHash: fmt.Sprintf("%x", sha256.Sum256(data)), IncomingHash: "checked in catalog update",
	}
	move, err := openInspectorRepresentation(repo, entry, true)
	if err != nil {
		t.Fatal(err)
	}
	defer move.Close()
	for _, path := range []string{active, parent, filepath.Join(repo, inspectorRepresentationStash(entry.ID))} {
		if err := os.Rename(path, path+".substituted"); err == nil {
			t.Fatalf("mounted path was replaceable during a guarded mutation: %s", path)
		}
	}
	if err := os.WriteFile(active, []byte("external write"), 0o600); err == nil {
		t.Fatal("the checked original was writable during replacement")
	}
}
