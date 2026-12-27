//go:build linux || windows

package service

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"loom/internal/store"
)

func TestAssetPathTextResolvesRegisteredOriginal(t *testing.T) {
	ctx := t.Context()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	folder := filepath.Join(repo.Path, "nested", "assets")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "linked.png")
	target := filepath.Join(t.TempDir(), "original.png")
	writeContainedLinkImage(t, target, ".png", color.RGBA{R: 220, A: 255})
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("file symlink unavailable: %v", err)
	}
	if _, err := repo.ScanAndRegisterImages(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListImages()
	if err != nil || len(rows) != 1 || rows[0].FilePath != path {
		t.Fatalf("scan nested link: %d / %v", len(rows), err)
	}
	row := rows[0]
	canonical, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	check := func(wantPath string, wantErr error) {
		t.Helper()
		var want []string
		if wantPath != "" {
			want = []string{wantPath}
		}
		got, err := ResolveAssetPathsForClipboard(ctx, repo.Path, []LibraryRow{{ID: row.ID, FilePath: path}})
		if !slices.Equal(got, want) || !errors.Is(err, wantErr) {
			t.Fatalf("registered entry: got %q / %v, want %q / %v", got, err, wantPath, wantErr)
		}
	}
	check(canonical, nil)
	got, err := ResolveRelativeAssetPathsForClipboard(ctx, repo.Path, []LibraryRow{{ID: row.ID, FilePath: path}})
	if want := []string{filepath.Join("nested", "assets", "linked.png")}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("repository-relative linked path: got %q / %v, want %q", got, err, want)
	}

	if got, err := ResolveAssetPathsForClipboard(ctx, repo.Path, []LibraryRow{
		{ID: row.ID, FilePath: path}, {ID: row.ID, FilePath: target},
	}); !errors.Is(err, ErrStaleImagePath) || got != nil {
		t.Fatalf("batch with unregistered later entry produced paths: %q / %v", got, err)
	}
	if err := CheckAssetFileLocation(ctx, repo.Path, row.ID, path); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("file-opening proof admitted symlink: %v", err)
	}

	hop := filepath.Join(filepath.Dir(target), "hop")
	if err := os.Symlink(filepath.Base(target), hop); err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(filepath.Dir(path), hop)
	if err != nil || filepath.IsAbs(relative) {
		t.Fatalf("expected relative link: %q / %v", relative, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relative, path); err != nil {
		t.Fatal(err)
	}
	check(canonical, nil)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	check("", os.ErrNotExist)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("", ErrStaleImagePath)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	check("", ErrStaleImagePath)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	writeContainedLinkImage(t, path, ".png", color.RGBA{R: 180, A: 255})
	check(path, nil)
}

type clipboardLaterRowContext struct {
	context.Context
	checks         int
	beforeLaterRow func()
}

func (ctx *clipboardLaterRowContext) Err() error {
	ctx.checks++
	if ctx.checks == 2 {
		ctx.beforeLaterRow()
	}
	return ctx.Context.Err()
}

func TestAssetPathTextRejectsEarlierLinkRetargetDuringBatch(t *testing.T) {
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	external := t.TempDir()
	initial, next := filepath.Join(external, "initial.png"), filepath.Join(external, "next.png")
	writeContainedLinkImage(t, initial, ".png", color.RGBA{R: 220, A: 255})
	if err := os.Link(initial, next); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	hop := filepath.Join(external, "hop")
	if err := os.Symlink(initial, hop); err != nil {
		t.Skipf("file symlinks unavailable: %v", err)
	}
	alias, second := filepath.Join(repo.Path, "alias.png"), filepath.Join(repo.Path, "second.png")
	if err := os.Symlink(hop, alias); err != nil {
		t.Fatal(err)
	}
	writeContainedLinkImage(t, second, ".png", color.RGBA{B: 180, A: 255})
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	registered, err := repo.ListImages()
	if err != nil || len(registered) != 2 {
		t.Fatalf("register selected rows: %v / %v", registered, err)
	}
	var rows []LibraryRow
	for _, path := range []string{alias, second} {
		for _, row := range registered {
			if row.FilePath == path {
				rows = append(rows, LibraryRow{ID: row.ID, FilePath: row.FilePath})
			}
		}
	}
	if len(rows) != 2 {
		t.Fatalf("expected both selected paths: %+v", rows)
	}
	root, err := os.OpenRoot(repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := &clipboardLaterRowContext{Context: t.Context(), beforeLaterRow: func() {
		// Retarget the intermediary after proving the first row. The
		// registered link entry and ultimate file identity remain the same.
		if err := os.Remove(hop); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(next, hop); err != nil {
			t.Fatal(err)
		}
	}}
	got, err := resolveAssetFileEntries(ctx, repo, root, rows, true, false)
	if !errors.Is(err, ErrStaleImagePath) || got != nil {
		t.Fatalf("returned an obsolete target after the later lookup: %q / %v", got, err)
	}
}
