package nativeui

import (
	"context"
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
	entered     chan context.Context
	release     chan struct{}
	releaseOnce sync.Once
	firstCall   sync.Once
}

func newAssetListStatGate() *assetListStatGate {
	return &assetListStatGate{entered: make(chan context.Context, 1), release: make(chan struct{})}
}

func (g *assetListStatGate) beforeStat(ctx context.Context, _ string) {
	g.firstCall.Do(func() {
		g.entered <- ctx
		<-g.release
	})
}

func (g *assetListStatGate) open() {
	g.releaseOnce.Do(func() { close(g.release) })
}

func TestNativeAssetsListSupersessionCancelsOnlyObsoleteLoad(t *testing.T) {
	isolateConfigDir(t)
	baseline := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "baseline"))
	targetPath := disposableAssetRepository(t, "superseded target")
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
	loadContext := awaitAssetListGate(t, gate)
	assertLoadSideEffects(t, targetPath)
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
		t.Fatal("obsolete navigation completed while the real pre-stat gate was held")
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

func TestNativeAssetsListCloseCancellationKeepsLedgerAndAllowsReopen(t *testing.T) {
	queryErr := errors.New("asset query failed")
	for _, test := range []struct {
		name    string
		wantErr error
	}{
		{name: "expected cancellation"},
		{name: "real error racing cancellation", wantErr: queryErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateConfigDir(t)
			baseline := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "baseline"))
			targetPath := disposableAssetRepository(t, "close target")
			desktop, _, tester := newAssetCancellationDesktop(t, baseline)
			baseWorkspace := desktop.workspace
			desktop.selectedID = baseWorkspace.Assets[0].ID
			desktop.page = canvasPage
			desktop.pairingFilter = pairingPaired
			tester.Frame()

			gate := newAssetListStatGate()
			desktop.workspaceLoader = func(ctx context.Context, repository repoapp.Repository) (*WorkspaceData, error) {
				workspace, err := gatedWorkspaceLoad(ctx, repository, targetPath, gate)
				// Preserve an independent operation failure beside cancellation for the owner ledger.
				if test.wantErr != nil && errors.Is(err, context.Canceled) {
					return nil, errors.Join(err, test.wantErr)
				}
				return workspace, err
			}
			t.Cleanup(func() {
				gate.open()
				closeDesktopAndWait(t, desktop)
			})

			desktop.openRepository(targetPath)
			navigationID := activeNavigationID(t, desktop)
			loadContext := awaitAssetListGate(t, gate)
			assertLoadSideEffects(t, targetPath)

			desktop.Close()
			awaitSignal(t, loadContext.Done(), "closing Assets-list context cancellation")
			if !errors.Is(loadContext.Err(), context.Canceled) {
				t.Fatalf("closing list context error = %v", loadContext.Err())
			}
			select {
			case <-desktop.owner.completion(navigationID):
				t.Fatal("closing navigation completed while the real pre-stat gate was held")
			default:
			}
			short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			waitErr := desktop.WaitForShutdown(short)
			cancel()
			if !errors.Is(waitErr, context.DeadlineExceeded) || !strings.Contains(waitErr.Error(), "may still be running") {
				t.Fatalf("shutdown while the stat gate was held = %v, want incomplete-work timeout", waitErr)
			}

			gate.open()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			shutdownErr := desktop.WaitForShutdown(ctx)
			cancel()
			outcome, ok := desktop.owner.Outcome(navigationID)
			count, sample := desktop.owner.shutdownFailureSummary()
			if !ok {
				t.Fatal("closed navigation outcome was not retained")
			}
			if test.wantErr == nil {
				if shutdownErr != nil || outcome.Status != commandCanceled || !errors.Is(outcome.Err, context.Canceled) || count != 0 {
					t.Fatalf("expected cancellation outcome=%#v shutdown=%v failureCount=%d", outcome, shutdownErr, count)
				}
			} else if !errors.Is(shutdownErr, test.wantErr) || outcome.Status != commandFailed ||
				!errors.Is(outcome.Err, test.wantErr) || !errors.Is(outcome.Err, context.Canceled) || count != 1 || !errors.Is(sample.Err, test.wantErr) {
				t.Fatalf("racing error was suppressed: outcome=%#v shutdown=%v failureCount=%d sample=%#v", outcome, shutdownErr, count, sample)
			}
			if desktop.workspace != baseWorkspace || desktop.selectedID != baseWorkspace.Assets[0].ID ||
				desktop.page != canvasPage || desktop.pairingFilter != pairingAll || desktop.errorText != "" {
				t.Fatalf("close changed retained workspace state or leaked an error: workspaceSame=%v selection=%d page=%d pairing=%d error=%q",
					desktop.workspace == baseWorkspace, desktop.selectedID, desktop.page, desktop.pairingFilter, desktop.errorText)
			}
			tester.Frame()
			if tester.HasText("Could not load assets.") || tester.HasText("asset query failed") {
				t.Fatalf("closed navigation changed visible baseline: %q", tester.Texts())
			}
			closeDesktopAndWait(t, desktop)

			reopened := NewDesktop(nil)
			reopenedDispatcher := newQueuedDispatcher()
			reopened.attachDispatcher(reopenedDispatcher)
			t.Cleanup(func() { closeDesktopAndWait(t, reopened) })
			reopened.openRepository(targetPath)
			awaitDesktopLoad(t, reopened, reopenedDispatcher)
			if reopened.workspace == nil || reopened.workspace.Repository.Path != targetPath || len(reopened.workspace.Assets) != 1 ||
				reopened.workspace.Assets[0].Width != 32 || reopened.workspace.Assets[0].Height != 24 {
				t.Fatalf("reopened repository after %s = %#v", test.name, reopened.workspace)
			}
		})
	}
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

func gatedWorkspaceLoad(ctx context.Context, repository repoapp.Repository, targetPath string, gate *assetListStatGate) (*WorkspaceData, error) {
	if repository.Path != targetPath {
		return LoadWorkspaceContext(ctx, repository)
	}
	return loadWorkspaceContext(ctx, repository, func(ctx context.Context, path string, query service.LibraryQuery) ([]service.LibraryRow, error) {
		return service.ListImagesContextWithBeforeStat(ctx, path, query, gate.beforeStat)
	})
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

func awaitAssetListGate(t *testing.T, gate *assetListStatGate) context.Context {
	t.Helper()
	select {
	case ctx := <-gate.entered:
		return ctx
	case <-time.After(2 * time.Second):
		t.Fatal("real SQLite Assets list did not reach the pre-stat gate")
		return nil
	}
}

func assertLoadSideEffects(t *testing.T, path string) {
	t.Helper()
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	closeErr := repo.Close()
	if err != nil || closeErr != nil || len(images) != 1 || images[0].Width != 32 || images[0].Height != 24 {
		t.Fatalf("LoadCanvas registration/dimension side effects = %#v, query error=%v close error=%v", images, err, closeErr)
	}
	recent, err := repoapp.New(nil).ListRecent()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range recent {
		if item.Path == path {
			return
		}
	}
	t.Fatalf("repository open did not preserve its recent-list side effect: %q not in %#v", path, recent)
}
