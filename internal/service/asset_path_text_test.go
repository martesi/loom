//go:build linux || windows

package service

import (
	"errors"
	"image/color"
	"os"
	"testing"
)

func TestAssetPathTextCopiesRegisteredEntryWithoutFollowingLink(t *testing.T) {
	s, row, path, target := linkedLightboxTestSource(t)
	defer s.CloseError()
	ctx := t.Context()
	repo := s.inner.repo.Path
	check := func(want error) {
		t.Helper()
		if err := CheckAssetPathForClipboard(ctx, repo, row.ID, path); !errors.Is(err, want) {
			t.Fatalf("registered entry: got %v, want %v", err, want)
		}
	}
	check(nil)
	if err := CheckAssetPathForClipboard(ctx, repo, row.ID, target); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("unregistered target accepted: %v", err)
	}
	if err := CheckAssetFileLocation(ctx, repo, row.ID, path); !errors.Is(err, ErrStaleImagePath) {
		t.Fatalf("file-opening proof admitted symlink: %v", err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	check(nil) // The registered path names the link, even if its target vanishes.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check(ErrStaleImagePath)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	check(ErrStaleImagePath)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	writeContainedLinkImage(t, path, ".png", color.RGBA{R: 180, A: 255})
	check(nil)
}
