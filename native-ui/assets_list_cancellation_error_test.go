package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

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
	var shutdownSyntaxErr *json.SyntaxError
	if !errors.As(shutdownErr, &shutdownSyntaxErr) || shutdownSyntaxErr != capturedSyntaxErr {
		t.Fatalf("shutdown error lost the captured JSON syntax error: err=%v cause=%v", shutdownErr, getterFailure.err)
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
	var shutdownSyntaxErr *json.SyntaxError
	if !errors.As(shutdownErr, &shutdownSyntaxErr) || shutdownSyntaxErr != syntaxErr {
		t.Fatalf("post-return shutdown error lost the JSON syntax error: err=%v cause=%v", shutdownErr, syntaxErr)
	}
	if errors.Is(outcome.Err, context.Canceled) || errors.Is(shutdownErr, context.Canceled) {
		t.Fatalf("post-return viewport failure was misclassified as cancellation: outcome=%v shutdown=%v", outcome.Err, shutdownErr)
	}
	assertRepositoryStateUnchanged(t, targetPath, gateSnapshot)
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
