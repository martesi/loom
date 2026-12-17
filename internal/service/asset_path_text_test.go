//go:build linux || windows

package service

import (
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestAssetPathTextResolvesRegisteredOriginal(t *testing.T) {
	s, row, _, target := linkedLightboxTestSource(t)
	defer s.CloseError()
	ctx := t.Context()
	repo, path := s.inner.repo.Path, row.FilePath
	canonical, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	check := func(wantPath string, wantErr error) {
		t.Helper()
		got, err := ResolveAssetPathForClipboard(ctx, repo, row.ID, path)
		if got != wantPath || !errors.Is(err, wantErr) {
			t.Fatalf("registered entry: got %q / %v, want %q / %v", got, err, wantPath, wantErr)
		}
	}
	check(canonical, nil)
	if _, err := ResolveAssetPathForClipboard(ctx, repo, row.ID, target); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("unregistered target accepted as input: %v", err)
	}
	if err := CheckAssetFileLocation(ctx, repo, row.ID, path); !errors.Is(err, ErrStaleImagePath) {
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
