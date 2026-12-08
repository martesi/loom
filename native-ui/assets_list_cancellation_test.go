package nativeui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"loom/internal/repoapp"
)

type assetListStatGate struct {
	entered     chan assetListStatResult
	release     chan struct{}
	releaseOnce sync.Once
	mu          sync.Mutex
	results     []assetListStatResult
}

type assetListStatResult struct {
	ctx  context.Context
	path string
	info os.FileInfo
	err  error
}

func newAssetListStatGate() *assetListStatGate {
	return &assetListStatGate{entered: make(chan assetListStatResult, 1), release: make(chan struct{})}
}

func (g *assetListStatGate) afterStat(ctx context.Context, path string, info os.FileInfo, err error) {
	g.mu.Lock()
	result := assetListStatResult{ctx: ctx, path: path, info: info, err: err}
	g.results = append(g.results, result)
	call := len(g.results)
	g.mu.Unlock()
	if call == 2 {
		g.entered <- result
		<-g.release
	}
}

func (g *assetListStatGate) statResults() []assetListStatResult {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]assetListStatResult(nil), g.results...)
}

func (g *assetListStatGate) open() {
	g.releaseOnce.Do(func() { close(g.release) })
}

func TestNativeAssetsListSupersessionCancelsOnlyObsoleteLoad(t *testing.T) {
	isolateConfigDir(t)
	baseline := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "baseline"))
	targetPath, expiredPath := disposableCancellationRepository(t, "superseded target")
	latestPath := disposableAssetRepository(t, "latest target")
	desktop, dispatcher, tester := newAssetCancellationDesktop(t, baseline)
	baseWorkspace := desktop.workspace
	desktop.selectedID = baseWorkspace.Assets[0].ID
	desktop.page = canvasPage
	desktop.pairingFilter = pairingPaired
	tester.Frame()

	gate := newAssetListStatGate()
	latestStarted := make(chan struct{}, 1)
	desktop.workspaceLoader = func(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
		if repository.Path == latestPath {
			latestStarted <- struct{}{}
		}
		return gatedWorkspaceLoad(ctx, repository, targetPath, gate)
	}
	t.Cleanup(func() {
		gate.open()
		closeDesktopAndWait(t, desktop)
	})

	desktop.openRepository(targetPath)
	obsoleteID := activeNavigationID(t, desktop)
	gatedStat := awaitAssetListGate(t, gate)
	loadContext := gatedStat.ctx
	gateSnapshot := snapshotRepositoryState(t, targetPath)
	assertLoadSideEffects(t, targetPath, expiredPath, gateSnapshot)
	assertGatedStatPrefix(t, gate, gateSnapshot.activePaths)
	if loadContext.Err() != nil {
		t.Fatalf("new Assets-list context was already canceled: %v", loadContext.Err())
	}

	desktop.openRepository(latestPath)
	currentID := activeNavigationID(t, desktop)
	if currentID == obsoleteID {
		t.Fatalf("superseding navigation retained command ID %d", currentID)
	}
	awaitSignal(t, loadContext.Done(), "obsolete Assets-list context cancellation")
	if !errors.Is(loadContext.Err(), context.Canceled) {
		t.Fatalf("obsolete list context error = %v", loadContext.Err())
	}
	select {
	case <-desktop.owner.completion(obsoleteID):
		t.Fatal("obsolete navigation completed while the second real-stat return was held")
	default:
	}
	select {
	case <-latestStarted:
		t.Fatal("serialized owner started the replacement load before the gated work released")
	default:
	}
	if desktop.workspace != baseWorkspace || desktop.selectedID != baseWorkspace.Assets[0].ID ||
		desktop.page != canvasPage || desktop.pairingFilter != pairingPaired || !desktop.loading || desktop.errorText != "" {
		t.Fatalf("supersession changed baseline state before replacement completion: workspaceSame=%v selection=%d page=%d pairing=%d loading=%v error=%q",
			desktop.workspace == baseWorkspace, desktop.selectedID, desktop.page, desktop.pairingFilter, desktop.loading, desktop.errorText)
	}
	tester.Frame()
	if !tester.HasText("Loading repository data…") {
		t.Fatalf("MyGo Tester did not show the retained workspace loading state: %q", tester.Texts())
	}

	gate.open()
	awaitSignal(t, latestStarted, "replacement workspace load")
	awaitDesktopLoad(t, desktop, dispatcher)
	awaitCommand(t, desktop.owner, obsoleteID)
	assertGatedStatPrefix(t, gate, gateSnapshot.activePaths)
	afterSupersession := snapshotRepositoryState(t, targetPath)
	assertRepositoryDatabaseUnchanged(t, gateSnapshot, afterSupersession)
	assertRecentOpenApplied(t, gateSnapshot.config, afterSupersession.config, latestPath)
	obsolete, ok := desktop.owner.Outcome(obsoleteID)
	if !ok || obsolete.Status != commandCanceled || !errors.Is(obsolete.Err, context.Canceled) {
		t.Fatalf("obsolete navigation outcome = %#v found=%v, want expected cancellation", obsolete, ok)
	}
	if desktop.workspace == nil || desktop.workspace.Repository.Path != latestPath || desktop.errorText != "" {
		t.Fatalf("stale cancellation displaced the latest workspace: workspace=%#v error=%q", desktop.workspace, desktop.errorText)
	}
	tester.Frame()
	if tester.HasText("context canceled") || tester.HasText("Could not load assets.") {
		t.Fatalf("stale cancellation reached MyGo Tester: %q", tester.Texts())
	}
}

func TestNativeAssetsListCloseCancellationKeepsStateAndAllowsReopen(t *testing.T) {
	isolateConfigDir(t)
	baseline := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "baseline"))
	targetPath, expiredPath := disposableCancellationRepository(t, "close target")
	desktop, _, tester := newAssetCancellationDesktop(t, baseline)
	baseWorkspace := desktop.workspace
	desktop.selectedID = baseWorkspace.Assets[0].ID
	desktop.page = canvasPage
	desktop.pairingFilter = pairingPaired
	tester.Frame()

	gate := newAssetListStatGate()
	desktop.workspaceLoader = func(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
		return gatedWorkspaceLoad(ctx, repository, targetPath, gate)
	}
	t.Cleanup(func() {
		gate.open()
		closeDesktopAndWait(t, desktop)
	})

	desktop.openRepository(targetPath)
	navigationID := activeNavigationID(t, desktop)
	gatedStat := awaitAssetListGate(t, gate)
	loadContext := gatedStat.ctx
	gateSnapshot := snapshotRepositoryState(t, targetPath)
	assertLoadSideEffects(t, targetPath, expiredPath, gateSnapshot)
	assertGatedStatPrefix(t, gate, gateSnapshot.activePaths)

	desktop.Close()
	awaitSignal(t, loadContext.Done(), "closing Assets-list context cancellation")
	if !errors.Is(loadContext.Err(), context.Canceled) {
		t.Fatalf("closing list context error = %v", loadContext.Err())
	}
	select {
	case <-desktop.owner.completion(navigationID):
		t.Fatal("closing navigation completed while the real second-stat return was held")
	default:
	}
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	waitErr := desktop.WaitForShutdown(short)
	cancel()
	if !errors.Is(waitErr, context.DeadlineExceeded) || !strings.Contains(waitErr.Error(), "may still be running") {
		t.Fatalf("shutdown while the stat return was held = %v, want incomplete-work timeout", waitErr)
	}

	gate.open()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	shutdownErr := desktop.WaitForShutdown(ctx)
	cancel()
	outcome, ok := desktop.owner.Outcome(navigationID)
	count, _ := desktop.owner.shutdownFailureSummary()
	if !ok || shutdownErr != nil || outcome.Status != commandCanceled || !errors.Is(outcome.Err, context.Canceled) || count != 0 {
		t.Fatalf("expected close cancellation outcome=%#v found=%v shutdown=%v failureCount=%d", outcome, ok, shutdownErr, count)
	}
	assertGatedStatPrefix(t, gate, gateSnapshot.activePaths)
	if desktop.workspace != baseWorkspace || desktop.selectedID != baseWorkspace.Assets[0].ID ||
		desktop.page != canvasPage || desktop.pairingFilter != pairingAll || desktop.errorText != "" {
		t.Fatalf("close changed retained workspace state or leaked an error: workspaceSame=%v selection=%d page=%d pairing=%d error=%q",
			desktop.workspace == baseWorkspace, desktop.selectedID, desktop.page, desktop.pairingFilter, desktop.errorText)
	}
	tester.Frame()
	if tester.HasText("Could not load assets.") || tester.HasText("context canceled") {
		t.Fatalf("closed navigation changed visible baseline: %q", tester.Texts())
	}
	assertRepositoryStateUnchanged(t, targetPath, gateSnapshot)
	closeDesktopAndWait(t, desktop)

	reopened := NewDesktop(nil)
	reopenedDispatcher := newQueuedDispatcher()
	reopened.attachDispatcher(reopenedDispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, reopened) })
	reopened.openRepository(targetPath)
	awaitDesktopLoad(t, reopened, reopenedDispatcher)
	if reopened.workspace == nil || reopened.workspace.Repository.Path != targetPath || len(reopened.workspace.Assets) != 3 {
		t.Fatalf("reopened repository workspace = %#v", reopened.workspace)
	}
	for _, asset := range reopened.workspace.Assets {
		if asset.Width != 32 || asset.Height != 24 {
			t.Errorf("reopened asset %q dimensions = %d×%d, want 32×24", asset.FileName, asset.Width, asset.Height)
		}
	}
	afterReopen := snapshotRepositoryState(t, targetPath)
	assertRepositoryDatabaseUnchanged(t, gateSnapshot, afterReopen)
	assertRecentOpenApplied(t, gateSnapshot.config, afterReopen.config, targetPath)
}
