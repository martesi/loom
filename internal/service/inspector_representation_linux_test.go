//go:build linux

package service

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"loom/internal/store"
)

func TestLinuxInspectorReplacementPreservesFilesOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"occupied destination", store.ErrMoveCollision},
		{"stash symlink", ErrLightboxExportPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, asset := lightboxExportFixture(t)
			original, err := os.ReadFile(asset.FilePath)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(asset.FilePath)
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(root, "original.jpg")
			outside := t.TempDir()
			const occupied = "keep this external file"
			switch tc.name {
			case "occupied destination":
				// This file is not yet registered; the disk move must
				// reject it, restore the original, and roll back history.
				if err := os.WriteFile(target, []byte(occupied), 0o600); err != nil {
					t.Fatal(err)
				}
			case "stash symlink":
				if err := os.MkdirAll(filepath.Join(root, ".loom", "trash"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(root, ".loom", "trash", "replacements")); err != nil {
					t.Fatal(err)
				}
			}
			repo, unlock, err := openOperationRepo(root)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			defer repo.Close()
			identity := store.FileIdentityAt(asset.FilePath, info)
			if err := replaceInspectorRepresentation(t.Context(), repo, asset, identity, ".jpg", strings.NewReader("encoded"), fmt.Sprintf("%x", sha256.Sum256([]byte("encoded")))); !errors.Is(err, tc.want) {
				t.Fatalf("Replace error = %v; want %v", err, tc.want)
			}
			if got, err := os.ReadFile(asset.FilePath); err != nil || !bytes.Equal(got, original) {
				t.Fatalf("Replace changed the original: %v", err)
			}
			row, err := repo.GetImageByID(asset.ID)
			if err != nil || row.FilePath != asset.FilePath || row.SourceRevision != asset.SourceRevision {
				t.Fatalf("rejected Replace updated the catalog: %+v; %v", row, err)
			}
			var count int
			if err := repo.DB.QueryRow("SELECT COUNT(*) FROM operation_log").Scan(&count); err != nil || count != 0 {
				t.Fatalf("rejected Replace left history: %d; %v", count, err)
			}
			switch tc.name {
			case "occupied destination":
				if got, err := os.ReadFile(target); err != nil || string(got) != occupied {
					t.Fatalf("Replace changed the existing target: %v", err)
				}
				if got, err := os.ReadDir(filepath.Join(root, inspectorRepresentationStash(asset.ID))); err != nil || len(got) != 0 {
					t.Fatalf("Replace left staged files: %v; %v", got, err)
				}
			case "stash symlink":
				if got, err := os.ReadDir(outside); err != nil || len(got) != 0 {
					t.Fatalf("Replace wrote outside the repository: %v; %v", got, err)
				}
			}
		})
	}
}
