package nativeui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestRelationshipBackWaitsForSuccessfulCameraBeforeCancelingPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	lookupReady := make(chan service.PreviewResult, 1)
	lookupCanceled := make(chan struct{}, 1)
	releaseLookup := make(chan struct{})
	var lookupReleaseOnce sync.Once
	t.Cleanup(func() { lookupReleaseOnce.Do(func() { close(releaseLookup) }) })
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
			select {
			case <-ctx.Done():
				lookupCanceled <- struct{}{}
			case <-releaseLookup:
			}
		}
		return result, err
	}
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	awaitReadyPreviewResult(t, lookupReady)

	cameraStarted, releaseCamera := make(chan struct{}), make(chan struct{})
	var cameraStartOnce, cameraReleaseOnce sync.Once
	t.Cleanup(func() { cameraReleaseOnce.Do(func() { close(releaseCamera) }) })
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			cameraStartOnce.Do(func() { close(cameraStarted) })
			<-releaseCamera
		}
		return execute(command)
	})
	desktop.changeCamera(service.Viewport{Zoom: 1.25})
	cameraID := desktop.cameraCommandID
	awaitSignal(t, cameraStarted, "held successful camera save")
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back while camera save is pending: %v; texts=%q", err, tester.Texts())
	}
	navigationID := desktop.activeID
	if slot := desktop.owner.CurrentNavigationOutcome(); slot.ID != navigationID || slot.Terminal || slot.Transition.kind != navigationBackToRecent {
		t.Fatalf("Back did not wait on the camera command: %#v", slot)
	}
	if desktop.workspace == nil || desktop.selectedID != derivedID {
		t.Fatalf("pending Back changed the mounted preview selection: workspace=%#v selection=%d", desktop.workspace, desktop.selectedID)
	}
	select {
	case <-lookupCanceled:
		t.Fatal("Back canceled the preview before the successful camera save completed")
	default:
	}

	cameraReleaseOnce.Do(func() { close(releaseCamera) })
	awaitCommand(t, desktop.owner, cameraID)
	awaitCommand(t, desktop.owner, navigationID)
	awaitDesktopLoad(t, desktop, dispatcher)
	if outcome, ok := desktop.owner.Outcome(cameraID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("camera save outcome = %#v, retained=%v", outcome, ok)
	}
	if desktop.workspace != nil || desktop.selectedID != 0 {
		t.Fatalf("successful Back did not commit Recent after camera save: workspace=%#v selection=%d", desktop.workspace, desktop.selectedID)
	}
	awaitSignal(t, lookupCanceled, "preview cancellation after successful Back commit")
}

func TestSuccessfulBackRunsPreviewCancellationAfterBoundaryUnlock(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	lookupReady := make(chan service.PreviewResult, 1)
	releaseLookup := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseLookup) }) })
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
			select {
			case <-ctx.Done():
			case <-releaseLookup:
			}
		}
		return result, err
	}
	clickRelationshipAction(t, tester, desktop, canvasPage, "derived.png · "+fmt.Sprint(derivedID))
	awaitReadyPreviewResult(t, lookupReady)

	desktop.preview.mu.Lock()
	activeCancel := desktop.preview.activeCancel
	if activeCancel == nil {
		desktop.preview.mu.Unlock()
		t.Fatal("gated preview has no active cancellation")
	}
	reentered := make(chan bool, 1)
	desktop.preview.activeCancel = func() {
		activeCancel()
		// Probe without blocking if cancellation is ever moved back inside the
		// boundary. A direct runOnUI call there would deadlock the test itself.
		probeDeadline := time.NewTimer(3 * time.Second)
		probeTicker := time.NewTicker(time.Millisecond)
		defer probeDeadline.Stop()
		defer probeTicker.Stop()
		for {
			if desktop.uiMu.TryLock() {
				desktop.uiMu.Unlock()
				reentered <- true
				return
			}
			select {
			case <-probeDeadline.C:
				reentered <- false
				return
			case <-probeTicker.C:
			}
		}
	}
	desktop.preview.mu.Unlock()

	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("Back with a reentrant cancellation callback: %v", err)
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	reenteredSeen := false
	for !reenteredSeen || desktop.loading {
		select {
		case boundaryWasReleased := <-reentered:
			reenteredSeen = true
			if !boundaryWasReleased {
				t.Fatal("preview cancellation ran while the shared UI boundary was held")
			}
		case update := <-dispatcher.updates:
			update()
		case <-deadline.C:
			t.Fatalf("timed out pumping UI callbacks (reentered=%v loading=%v)", reenteredSeen, desktop.loading)
		}
	}
	if !reenteredSeen {
		t.Fatal("preview cancellation did not observe the shared UI boundary unlocked")
	}
	if desktop.workspace != nil || desktop.selectedID != 0 {
		t.Fatalf("successful Back did not commit Recent: workspace=%#v selection=%d", desktop.workspace, desktop.selectedID)
	}
}

func TestNoOwnerSynchronousNavigationReleasesBoundaryAndNilDispatcherCreatesNoWorker(t *testing.T) {
	isolateConfigDir(t)
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(nil)
	if desktop.owner != nil || desktop.preview != nil {
		t.Fatalf("nil dispatcher created background UI workers: owner=%v preview=%v", desktop.owner != nil, desktop.preview != nil)
	}
	tester := ui.NewTester(desktop.View, 800, 500)
	tester.Frame()

	loadStarted := make(chan struct{})
	releaseLoad := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseLoad) }) }
	loadDone := make(chan struct{})
	var frameDone chan struct{}
	t.Cleanup(func() {
		release()
		waitForBoundaryTestGoroutine(t, loadDone, "no-owner navigation")
		waitForBoundaryTestGoroutine(t, frameDone, "no-owner navigation frame")
		closeNoOwnerDesktopAndWait(t, desktop)
	})
	go func() {
		desktop.startNavigation(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
			close(loadStarted)
			<-releaseLoad
			return nil, nil, nil
		}, navigationTransition{kind: navigationReplace})
		close(loadDone)
	}()
	awaitSignal(t, loadStarted, "synchronous no-owner load")

	frameDone = make(chan struct{})
	go func() {
		tester.Frame()
		close(frameDone)
	}()
	select {
	case <-frameDone:
	case <-time.After(3 * time.Second):
		t.Fatal("View could not enter the UI boundary while no-owner load was blocked")
	}

	release()
	awaitCompletion(t, loadDone, "synchronous no-owner navigation completion")
	if desktop.loading {
		t.Fatal("synchronous no-owner navigation left the desktop loading")
	}
}

func TestNoOwnerBlockedPickerReleasesBoundary(t *testing.T) {
	isolateConfigDir(t)
	releasePicker := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releasePicker) }) }
	picker := &gatedDirectoryPicker{started: make(chan struct{}), release: releasePicker}
	desktop := NewDesktop(picker)
	desktop.attachDispatcher(nil)
	tester := ui.NewTester(desktop.View, 800, 500)
	tester.Frame()

	openDone := make(chan struct{})
	var frameDone chan struct{}
	t.Cleanup(func() {
		release()
		waitForBoundaryTestGoroutine(t, openDone, "no-owner folder picker")
		waitForBoundaryTestGoroutine(t, frameDone, "no-owner picker frame")
		closeNoOwnerDesktopAndWait(t, desktop)
	})
	go func() {
		desktop.openFolder()
		close(openDone)
	}()
	awaitSignal(t, picker.started, "blocked no-owner folder picker")

	frameDone = make(chan struct{})
	go func() {
		tester.Frame()
		close(frameDone)
	}()
	select {
	case <-frameDone:
	case <-time.After(3 * time.Second):
		t.Fatal("View could not enter the UI boundary while folder picker was blocked")
	}

	release()
	awaitCompletion(t, openDone, "no-owner folder picker completion")
	if desktop.loading {
		t.Fatal("synchronous picker cancellation left the desktop loading")
	}
}

func TestNoOwnerShutdownWaitsForBlockedNavigation(t *testing.T) {
	isolateConfigDir(t)
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(nil)
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(release) }) }
	operationDone := make(chan struct{})
	t.Cleanup(func() {
		unlock()
		waitForBoundaryTestGoroutine(t, operationDone, "blocked no-owner navigation")
		closeNoOwnerDesktopAndWait(t, desktop)
	})
	go func() {
		defer close(operationDone)
		desktop.startNavigation(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
			close(started)
			<-release // model a service that does not honor context cancellation
			return nil, []repoapp.Repository{{Name: "late result"}}, nil
		}, navigationTransition{kind: navigationReplace})
	}()
	awaitSignal(t, started, "blocked no-owner navigation")

	desktop.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	waitErr := desktop.WaitForShutdown(ctx)
	cancel()
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		t.Fatalf("shutdown wait with blocked no-owner work = %v, want deadline", waitErr)
	}

	unlock()
	awaitCompletion(t, operationDone, "blocked no-owner navigation after release")
	ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := desktop.WaitForShutdown(ctx); err != nil {
		t.Fatalf("shutdown did not join released no-owner work: %v", err)
	}
	if !desktop.closed {
		t.Fatal("desktop was not closed")
	}
	if desktop.workspace != nil || len(desktop.recent) != 0 {
		t.Fatalf("blocked navigation published after Close: workspace=%#v recent=%#v", desktop.workspace, desktop.recent)
	}
}

type gatedDirectoryPicker struct {
	started chan struct{}
	release <-chan struct{}
}

func (p *gatedDirectoryPicker) PickDirectory(ctx context.Context, _ string) (string, error) {
	close(p.started)
	select {
	case <-p.release:
		return "", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func waitForBoundaryTestGoroutine(t *testing.T, done <-chan struct{}, description string) {
	t.Helper()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Errorf("timed out joining %s", description)
	}
}

func closeNoOwnerDesktopAndWait(t *testing.T, desktop *Desktop) {
	t.Helper()
	closed := make(chan struct{})
	go func() {
		desktop.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Errorf("timed out closing no-owner desktop")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := desktop.WaitForShutdown(ctx); err != nil {
		t.Errorf("no-owner desktop shutdown: %v", err)
	}
}
