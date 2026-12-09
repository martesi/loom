//go:build linux || windows

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestSaveLightboxOriginalRefusesUnsafeOrChangedPaths(t *testing.T) {
	repoPath, asset := lightboxExportFixture(t)
	original := asset.FilePath
	output := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, test := range []struct {
		name, source, target string
		ctx                  context.Context
		want                 error
	}{
		{"original is not a destination", original, original, t.Context(), os.ErrExist},
		{"wrong format", original, filepath.Join(output, "incorrect.webp"), t.Context(), ErrLightboxExportPath},
		{"different catalog path", filepath.Join(repoPath, "other.png"), filepath.Join(output, "wrong.png"), t.Context(), ErrStaleImagePath},
		{"internal repository folder", original, filepath.Join(repoPath, ".loom", "private.png"), t.Context(), ErrLightboxExportPath},
		{"canceled", original, filepath.Join(output, "canceled.png"), ctx, context.Canceled},
	} {
		t.Run(test.name, func(t *testing.T) {
			requested := asset
			requested.FilePath = test.source
			if err := SaveLightboxOriginal(test.ctx, repoPath, requested, test.target); !errors.Is(err, test.want) {
				t.Fatalf("export error = %v, want %v", err, test.want)
			}
		})
	}

	unverified := asset
	unverified.SourceFingerprint = ""
	if err := SaveLightboxOriginal(t.Context(), repoPath, unverified, filepath.Join(output, "unverified.png")); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("historical original without a verified fingerprint was allowed: %v", err)
	}

	// No new metadata lookup can authorize changed bytes at the same path.
	if err := os.WriteFile(original, []byte("replacement bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(output, "stale.png")
	if err := SaveLightboxOriginal(t.Context(), repoPath, asset, target); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("export did not reject stale original content: %v", err)
	}
	if entries, err := os.ReadDir(output); err != nil || len(entries) != 0 {
		t.Fatalf("refused actions left files in the destination: %v / %v", entries, err)
	}
}

func lightboxExportFixture(t *testing.T) (string, LibraryRow) {
	t.Helper()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	original := filepath.Join(repo.Path, "original.png")
	if err := os.WriteFile(original, []byte("registered test original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("expected one original: %v / %v", images, err)
	}
	image := images[0]
	return repo.Path, LibraryRow{ID: image.ID, FilePath: image.FilePath, SourceRevision: image.SourceRevision, SourceFingerprint: image.SourceFingerprint}
}

func assertLightboxExportRejectsRedirectedParent(t *testing.T, makeAlias func(*testing.T, string, string)) {
	t.Helper()
	repoPath, asset := lightboxExportFixture(t)
	root := t.TempDir()
	foreign := t.TempDir()
	alias := filepath.Join(root, "alias")
	makeAlias(t, alias, foreign)
	err := SaveLightboxOriginal(t.Context(), repoPath, asset, filepath.Join(alias, "saved.png"))
	if !errors.Is(err, ErrLightboxExportPath) {
		t.Fatalf("redirected parent did not fail closed: %v", err)
	}
	if got, err := os.ReadDir(foreign); err != nil || len(got) != 0 {
		t.Fatalf("redirected parent received export files: %v / %v", got, err)
	}
}
