//go:build windows

package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"loom/internal/store"
)

func TestWindowsInspectorReplacementPinsFileAndParents(t *testing.T) {
	db, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := db.Path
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
		BeforeIdentity: store.MoveFileIdentity(repo, active),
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

func TestWindowsInspectorReplacementRejectsStaleIdentityAndCatalogAlias(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{{"equal bytes but different file", ErrStaleImagePath},
		{"source revision changed", ErrStaleImagePath},
		{"missing catalog destination alias", store.ErrMoveCollision}} {
		t.Run(tc.name, func(t *testing.T) {
			path, asset := lightboxExportFixture(t)
			data, err := os.ReadFile(asset.FilePath)
			if err != nil {
				t.Fatal(err)
			}
			id := store.MoveFileIdentity(path, asset.FilePath)
			repo, unlock, err := openOperationRepo(path)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			defer repo.Close()
			switch tc.name {
			case "equal bytes but different file":
				if err := os.Rename(asset.FilePath, asset.FilePath+".saved"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(asset.FilePath, data, 0o600); err != nil {
					t.Fatal(err)
				}
			case "source revision changed":
				if _, err := repo.DB.Exec(`UPDATE images SET source_revision = source_revision + 1 WHERE id = ?`, asset.ID); err != nil {
					t.Fatal(err)
				}
			case "missing catalog destination alias":
				if _, err := repo.DB.Exec(`INSERT INTO images (file_path) VALUES (?)`, filepath.Join(path, "ORIGINAL.JPG")); err != nil {
					t.Fatal(err)
				}
			}
			if err := replaceInspectorRepresentation(t.Context(), repo, asset, id, ".jpg", strings.NewReader("compressed"), fmt.Sprintf("%x", sha256.Sum256([]byte("compressed")))); !errors.Is(err, tc.want) {
				t.Fatalf("replacement error = %v; want %v", err, tc.want)
			}
			if _, err := os.Stat(asset.FilePath); err != nil {
				t.Fatalf("rejected replacement moved the original: %v", err)
			}
			if next, err := repo.GetImageByID(asset.ID); err != nil || next.FilePath != asset.FilePath {
				t.Fatalf("rejected replacement changed catalog: %+v %v", next, err)
			}
		})
	}
}
