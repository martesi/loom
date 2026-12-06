package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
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

func TestNativeAssetsListViewportGetterFailureRacingCloseReachesLedger(t *testing.T) {
	isolateConfigDir(t)
	baseline := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "baseline"))
	targetPath, expiredPath := disposableCancellationRepository(t, "viewport error target")
	setMalformedCanvasViewport(t, targetPath)
	desktop, _, _ := newAssetCancellationDesktop(t, baseline)
	getterFailed := make(chan struct {
		ctx context.Context
		err error
	}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	openGate := func() { releaseOnce.Do(func() { close(release) }) }
	getRealViewport := (&service.ImageService{}).GetViewport
	desktop.workspaceLoader = func(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
		return loadWorkspaceContext(ctx, repository, service.ListImagesContext, func(path string) (*service.Viewport, error) {
			viewport, err := getRealViewport(path)
			if err != nil {
				getterFailed <- struct {
					ctx context.Context
					err error
				}{ctx: ctx, err: err}
				<-release
			}
			return viewport, err
		})
	}
	t.Cleanup(func() {
		openGate()
		closeDesktopAndWait(t, desktop)
	})

	desktop.openRepository(targetPath)
	navigationID := activeNavigationID(t, desktop)
	var getterFailure struct {
		ctx context.Context
		err error
	}
	select {
	case getterFailure = <-getterFailed:
	case <-time.After(2 * time.Second):
		t.Fatal("real GetViewport operation did not fail")
	}
	if getterFailure.err == nil || getterFailure.ctx.Err() != nil {
		t.Fatalf("genuine GetViewport failure before cancellation = %v, context error=%v", getterFailure.err, getterFailure.ctx.Err())
	}
	var capturedSyntaxErr *json.SyntaxError
	if !errors.As(getterFailure.err, &capturedSyntaxErr) || capturedSyntaxErr != getterFailure.err {
		t.Fatalf("raw GetViewport failure = %T (%v), want the captured JSON syntax error", getterFailure.err, getterFailure.err)
	}
	gateSnapshot := snapshotRepositoryState(t, targetPath)
	assertLoadSideEffects(t, targetPath, expiredPath, gateSnapshot)

	desktop.Close()
	awaitSignal(t, getterFailure.ctx.Done(), "closing viewport-getter navigation context")
	select {
	case <-desktop.owner.completion(navigationID):
		t.Fatal("navigation completed while the real GetViewport error was held before workspace wrapping")
	default:
	}
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	waitErr := desktop.WaitForShutdown(short)
	cancel()
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		t.Fatalf("shutdown while the real GetViewport error was held = %v, want incomplete-work timeout", waitErr)
	}

	openGate()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	shutdownErr := desktop.WaitForShutdown(ctx)
	cancel()
	outcome, ok := desktop.owner.Outcome(navigationID)
	count, sample := desktop.owner.shutdownFailureSummary()
	var ownerSyntaxErr *json.SyntaxError
	if !ok || outcome.Status != commandFailed || !errors.Is(outcome.Err, getterFailure.err) ||
		!errors.As(outcome.Err, &ownerSyntaxErr) || ownerSyntaxErr != capturedSyntaxErr ||
		!strings.Contains(outcome.Err.Error(), "load canvas camera") || !errors.Is(shutdownErr, getterFailure.err) ||
		count != 1 || sample.Err != outcome.Err {
		t.Fatalf("real viewport error did not survive workspace wrapping into owner/shutdown: outcome=%#v found=%v shutdown=%v count=%d sample=%#v want cause=%v",
			outcome, ok, shutdownErr, count, sample, getterFailure.err)
	}
	if errors.Is(outcome.Err, context.Canceled) || errors.Is(shutdownErr, context.Canceled) {
		t.Fatalf("real viewport failure was misclassified as cancellation: outcome=%v shutdown=%v", outcome.Err, shutdownErr)
	}
	assertRepositoryStateUnchanged(t, targetPath, gateSnapshot)
}

func TestNativeAssetsListPostReturnViewportFailureRacingCloseReachesLedger(t *testing.T) {
	isolateConfigDir(t)
	baseline := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "baseline"))
	targetPath, expiredPath := disposableCancellationRepository(t, "post-return viewport error target")
	setMalformedCanvasViewport(t, targetPath)
	desktop, _, _ := newAssetCancellationDesktop(t, baseline)
	loadFailed := make(chan struct {
		ctx context.Context
		err error
	}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	openGate := func() { releaseOnce.Do(func() { close(release) }) }
	desktop.workspaceLoader = func(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
		workspace, err := LoadWorkspaceContext(ctx, repository)
		if err != nil {
			loadFailed <- struct {
				ctx context.Context
				err error
			}{ctx: ctx, err: err}
			<-release
		}
		return workspace, err
	}
	t.Cleanup(func() {
		openGate()
		closeDesktopAndWait(t, desktop)
	})

	desktop.openRepository(targetPath)
	navigationID := activeNavigationID(t, desktop)
	var failedLoad struct {
		ctx context.Context
		err error
	}
	select {
	case failedLoad = <-loadFailed:
	case <-time.After(2 * time.Second):
		t.Fatal("LoadWorkspace did not return its real viewport failure")
	}
	if failedLoad.err == nil || failedLoad.ctx.Err() != nil || !strings.Contains(failedLoad.err.Error(), "load canvas camera") {
		t.Fatalf("post-return viewport failure before cancellation = %v, context error=%v", failedLoad.err, failedLoad.ctx.Err())
	}
	var syntaxErr *json.SyntaxError
	if !errors.As(failedLoad.err, &syntaxErr) {
		t.Fatalf("post-return viewport failure cause = %T (%v), want a real JSON syntax error", failedLoad.err, failedLoad.err)
	}
	gateSnapshot := snapshotRepositoryState(t, targetPath)
	assertLoadSideEffects(t, targetPath, expiredPath, gateSnapshot)

	desktop.Close()
	awaitSignal(t, failedLoad.ctx.Done(), "closing post-return viewport-failed navigation context")
	select {
	case <-desktop.owner.completion(navigationID):
		t.Fatal("navigation completed while its post-return operation error was held")
	default:
	}
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	waitErr := desktop.WaitForShutdown(short)
	cancel()
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		t.Fatalf("shutdown while post-return viewport error was held = %v, want incomplete-work timeout", waitErr)
	}

	openGate()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	shutdownErr := desktop.WaitForShutdown(ctx)
	cancel()
	outcome, ok := desktop.owner.Outcome(navigationID)
	count, sample := desktop.owner.shutdownFailureSummary()
	if !ok || outcome.Status != commandFailed || outcome.Err != failedLoad.err ||
		!errors.Is(shutdownErr, failedLoad.err) || count != 1 || sample.Err != failedLoad.err {
		t.Fatalf("post-return viewport error did not reach owner/shutdown intact: outcome=%#v found=%v shutdown=%v count=%d sample=%#v want=%v",
			outcome, ok, shutdownErr, count, sample, failedLoad.err)
	}
	if errors.Is(outcome.Err, context.Canceled) || errors.Is(shutdownErr, context.Canceled) {
		t.Fatalf("post-return viewport failure was misclassified as cancellation: outcome=%v shutdown=%v", outcome.Err, shutdownErr)
	}
	assertRepositoryStateUnchanged(t, targetPath, gateSnapshot)
}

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
	tester := ui.NewTester(desktop.View, 1000, 700)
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
	return path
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
	expiredPath := filepath.Join(path, ".loom", "trash", "expired.png")
	writePNG(t, expiredPath, color.RGBA{R: 200, G: 100, B: 70, A: 255})
	if _, err := repo.DB.Exec(`INSERT INTO images(file_path, trashed, trashed_at) VALUES (?, 1, ?)`,
		expiredPath, time.Now().Add(-31*24*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	return path, expiredPath
}

func setMalformedCanvasViewport(t *testing.T, repoPath string) {
	t.Helper()
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetSetting("canvas_viewport", "{"); err != nil {
		_ = repo.Close()
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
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
