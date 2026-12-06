//go:build !windows

package nativeui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func createRepositoryPathAlias(target, alias string) error {
	if err := os.Symlink(target, alias); err != nil {
		return classifyRepositoryPathAliasFailure(err)
	}
	return nil
}

func classifyRepositoryPathAliasFailure(err error) error {
	if errors.Is(err, errors.ErrUnsupported) {
		return fmt.Errorf("%w: create directory symlink: %w", errRepositoryPathAliasUnavailable, err)
	}
	return fmt.Errorf("create directory symlink: %w", err)
}

func TestUnixRepositoryPathAliasClassifierSyntheticUnsupported(t *testing.T) {
	// Synthetic: ordinary test filesystems do not reliably produce this errno.
	classified := classifyRepositoryPathAliasFailure(errors.ErrUnsupported)
	if !errors.Is(classified, errRepositoryPathAliasUnavailable) || !errors.Is(classified, errors.ErrUnsupported) {
		t.Fatalf("synthetic unsupported symlink error = %v, want unavailable classification with original cause", classified)
	}
}

func TestUnixRepositoryPathAliasPermissionFromReadOnlyParentIsNotSkipped(t *testing.T) {
	parent := t.TempDir()
	targetPath := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(targetPath, []byte("target"), 0o600); err != nil {
		t.Fatal(err)
	}
	aliasPath := filepath.Join(parent, "alias")
	t.Cleanup(func() {
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Errorf("restore temporary alias parent permissions: %v", err)
		}
		if err := os.Remove(aliasPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("remove temporary alias without following its target: %v", err)
		}
	})
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatalf("remove write permission from temporary alias parent: %v", err)
	}

	err := createRepositoryPathAlias(targetPath, aliasPath)
	if err == nil {
		if err := os.Remove(aliasPath); err != nil {
			t.Fatalf("remove alias created despite read-only parent permissions: %v", err)
		}
		if err := os.Chmod(parent, 0o700); err != nil {
			t.Fatalf("restore temporary alias parent permissions: %v", err)
		}
		t.Skip("effective identity can create a symlink in the read-only fixture parent")
	}
	if errors.Is(err, errRepositoryPathAliasUnavailable) {
		t.Skipf("filesystem reports directory symlinks unsupported before the permission check: %v", err)
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("actual symlink error with read-only parent = %v, want a wrapped, non-skippable permission failure", err)
	}
}
