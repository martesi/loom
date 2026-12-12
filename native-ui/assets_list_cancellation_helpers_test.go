package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func newAssetCancellationDesktop(t *testing.T, baseline repoapp.Repository) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(baseline.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	if desktop.workspace == nil || desktop.workspace.Repository.Path != baseline.Path || len(desktop.workspace.Assets) != 1 {
		t.Fatalf("baseline workspace = %#v", desktop.workspace)
	}
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Frame()
	return desktop, dispatcher, tester
}

func disposableAssetRepository(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(path, "fixture.png"), color.RGBA{R: 90, G: 140, B: 200, A: 255})
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	canonicalPath := repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return canonicalPath
}

func disposableCancellationRepository(t *testing.T, name string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first.png", "second.png", "third.png"} {
		writePNG(t, filepath.Join(path, name), color.RGBA{R: 90, G: 140, B: 200, A: 255})
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	canonicalPath := repo.Path
	expiredPath := filepath.Join(canonicalPath, ".loom", "trash", "expired.png")
	writePNG(t, expiredPath, color.RGBA{R: 200, G: 100, B: 70, A: 255})
	if _, err := repo.DB.Exec(`INSERT INTO images(file_path, trashed, trashed_at) VALUES (?, 1, ?)`,
		expiredPath, time.Now().Add(-31*24*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return canonicalPath, expiredPath
}

func gatedWorkspaceLoad(ctx context.Context, repository repoapp.Repository, targetPath string, gate *assetListStatGate) (*WorkspaceData, error) {
	if repository.Path != targetPath {
		return LoadWorkspaceContext(ctx, repository)
	}
	return loadWorkspaceContext(ctx, repository, func(ctx context.Context, path string, query service.LibraryQuery) ([]service.LibraryRow, error) {
		return service.ListImagesContextWithAfterStat(ctx, path, query, gate.afterStat)
	}, (&service.ImageService{}).GetViewport)
}

func activeNavigationID(t *testing.T, desktop *Desktop) uint64 {
	t.Helper()
	desktop.stateMu.Lock()
	defer desktop.stateMu.Unlock()
	if desktop.activeID == 0 {
		t.Fatal("navigation did not install an active owner ID")
	}
	return desktop.activeID
}

func awaitAssetListGate(t *testing.T, gate *assetListStatGate) assetListStatResult {
	t.Helper()
	select {
	case result := <-gate.entered:
		if result.info == nil || result.err != nil {
			t.Fatalf("gated real os.Stat result for %q = info %v err %v", result.path, result.info, result.err)
		}
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("real SQLite Assets list did not reach the second real-stat return gate")
		return assetListStatResult{}
	}
}

func assertGatedStatPrefix(t *testing.T, gate *assetListStatGate, eligiblePaths []string) {
	t.Helper()
	if len(eligiblePaths) < 3 {
		t.Fatalf("independent active Assets query found %d eligible paths, want at least three", len(eligiblePaths))
	}
	results := gate.statResults()
	if len(results) != 2 {
		t.Fatalf("gated Assets list made %d real os.Stat calls, want exactly two", len(results))
	}
	for i, result := range results {
		if result.path != eligiblePaths[i] || result.info == nil || result.err != nil {
			t.Errorf("gated real os.Stat result %d = path %q info %v err %v, want eligible path %q", i+1, result.path, result.info, result.err, eligiblePaths[i])
		}
	}
	if results[0].path == eligiblePaths[2] || results[1].path == eligiblePaths[2] {
		t.Fatalf("third independently eligible asset %q was statted before cancellation", eligiblePaths[2])
	}
}
