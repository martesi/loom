package nativeui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/repoapp"
)

var errRepositoryPathAliasUnavailable = errors.New("repository path alias unavailable")

func TestAssetsCancellationDirectoryAliasReachesRealGatedLoad(t *testing.T) {
	isolateConfigDir(t)
	canonicalPath, expiredPath := disposableCancellationRepository(t, "cancellation repository")
	aliasPath := filepath.Join(t.TempDir(), "repository alias")
	registerRepositoryPathAliasCleanup(t, aliasPath)
	if err := createRepositoryPathAlias(canonicalPath, aliasPath); err != nil {
		if errors.Is(err, errRepositoryPathAliasUnavailable) {
			t.Skipf("directory symlink or junction unavailable: %v", err)
		}
		t.Fatalf("create repository path alias: %v", err)
	}

	assertCanonicalRepositoryAliasReachesRealGatedLoad(t, canonicalPath, expiredPath, aliasPath)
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
