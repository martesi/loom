package nativeui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/repoapp"
)

var errRepositoryPathAliasUnavailable = errors.New("repository path alias unavailable")

func TestAssetsCancellationDirectoryAliasReachesRealGatedLoad(t *testing.T) {
	isolateConfigDir(t)
	canonicalPath, expiredPath := disposableCancellationRepository(t, "cancellation %TEMP% repository")
	aliasPath := filepath.Join(t.TempDir(), "repository %TEMP% alias")
	registerRepositoryPathAliasCleanup(t, aliasPath)
	if err := createRepositoryPathAlias(canonicalPath, aliasPath); err != nil {
		if errors.Is(err, errRepositoryPathAliasUnavailable) {
			t.Skipf("directory symlink unavailable: %v", err)
		}
		t.Fatalf("create repository path alias: %v", err)
	}

	assertCanonicalRepositoryAliasReachesRealGatedLoad(t, canonicalPath, expiredPath, aliasPath)
}

func TestRepositoryPathAliasFailureClassification(t *testing.T) {
	t.Run("unsupported symlink is unavailable", func(t *testing.T) {
		aliasPath := filepath.Join(t.TempDir(), "alias")
		err := classifyRepositoryPathAliasFailure(aliasPath, errors.ErrUnsupported, true, false)
		if !errors.Is(err, errRepositoryPathAliasUnavailable) {
			t.Fatalf("unsupported symlink error = %v, want explicit unavailable classification", err)
		}
	})

	t.Run("policy denial after writable parent check is unavailable", func(t *testing.T) {
		aliasPath := filepath.Join(t.TempDir(), "alias")
		err := classifyRepositoryPathAliasFailure(aliasPath, os.ErrPermission, false, true)
		if !errors.Is(err, errRepositoryPathAliasUnavailable) {
			t.Fatalf("policy-restricted symlink error = %v, want explicit unavailable classification", err)
		}
	})

	t.Run("inaccessible fixture parent is not skipped", func(t *testing.T) {
		aliasPath := filepath.Join(t.TempDir(), "missing parent", "alias")
		err := classifyRepositoryPathAliasFailure(aliasPath, os.ErrPermission, false, true)
		if err == nil || errors.Is(err, errRepositoryPathAliasUnavailable) || !errors.Is(err, os.ErrPermission) {
			t.Fatalf("permission error with inaccessible parent = %v, want a non-skippable fixture error", err)
		}
	})

	t.Run("unexpected creation error is not skipped", func(t *testing.T) {
		cause := errors.New("unexpected symlink failure")
		err := classifyRepositoryPathAliasFailure(filepath.Join(t.TempDir(), "alias"), cause, false, false)
		if errors.Is(err, errRepositoryPathAliasUnavailable) || !errors.Is(err, cause) {
			t.Fatalf("unexpected symlink error = %v, want its cause without unavailable classification", err)
		}
	})
}

func classifyRepositoryPathAliasFailure(aliasPath string, cause error, unsupported, policyRestricted bool) error {
	if unsupported {
		return fmt.Errorf("%w: symlink creation is unsupported: %w", errRepositoryPathAliasUnavailable, cause)
	}
	if !policyRestricted {
		return fmt.Errorf("create directory symlink: %w", cause)
	}

	probe, err := os.CreateTemp(filepath.Dir(aliasPath), ".loom-symlink-policy-probe-*")
	if err != nil {
		return fmt.Errorf("symlink creation was denied (%w), and the alias parent failed its write-access check: %w", cause, err)
	}
	probePath := probe.Name()
	if err := probe.Close(); err != nil {
		removeErr := os.Remove(probePath)
		return fmt.Errorf("close symlink policy probe: %w (probe removal error: %v)", err, removeErr)
	}
	if err := os.Remove(probePath); err != nil {
		return fmt.Errorf("remove symlink policy probe %q: %w", probePath, err)
	}
	return fmt.Errorf("%w: symlink creation was policy-restricted although the alias parent is writable: %w",
		errRepositoryPathAliasUnavailable, cause)
}

func registerRepositoryPathAliasCleanup(t *testing.T, aliasPath string) {
	t.Helper()
	t.Cleanup(func() {
		if err := os.Remove(aliasPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("remove repository path alias %q without following its target: %v", aliasPath, err)
		}
	})
}

func assertCanonicalRepositoryAliasReachesRealGatedLoad(t *testing.T, canonicalPath, expiredPath, aliasPath string) {
	t.Helper()
	opened, err := repoapp.New(nil).Open(aliasPath)
	if err != nil {
		t.Fatalf("open repository through alias %q: %v", aliasPath, err)
	}
	if opened.Path != canonicalPath {
		t.Fatalf("open through alias %q returned path %q, want exact fixture canonical path %q", aliasPath, opened.Path, canonicalPath)
	}

	gate := newAssetListStatGate()
	ctx, cancel := context.WithCancel(context.Background())
	loadDone := make(chan struct{})
	var loadErr error
	t.Cleanup(func() {
		cancel()
		gate.open()
		select {
		case <-loadDone:
		case <-time.After(2 * time.Second):
			t.Errorf("gated workspace load through alias %q did not stop after release", aliasPath)
		}
	})
	go func() {
		_, loadErr = gatedWorkspaceLoad(ctx, *opened, canonicalPath, gate)
		close(loadDone)
	}()

	stat := awaitAssetListGate(t, gate)
	if stat.ctx != ctx {
		t.Fatalf("gated real-stat context = %p, want alias workspace context %p", stat.ctx, ctx)
	}
	gateSnapshot := snapshotRepositoryState(t, canonicalPath)
	assertLoadSideEffects(t, canonicalPath, expiredPath, gateSnapshot)
	assertGatedStatPrefix(t, gate, gateSnapshot.activePaths)

	cancel()
	gate.open()
	select {
	case <-loadDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("gated workspace load through alias %q did not join after cancellation", aliasPath)
	}
	if !errors.Is(loadErr, context.Canceled) {
		t.Fatalf("workspace load through alias %q error = %v, want cancellation after the second real os.Stat", aliasPath, loadErr)
	}
	assertGatedStatPrefix(t, gate, gateSnapshot.activePaths)
	assertRepositoryStateUnchanged(t, canonicalPath, gateSnapshot)
}
