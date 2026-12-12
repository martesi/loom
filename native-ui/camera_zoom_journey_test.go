package nativeui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type signaledShutdownContext struct {
	context.Context
	waiting   chan struct{}
	mu        sync.Mutex
	doneCalls int
}

// Done signals on the third WaitForShutdown select: readiness, non-owner work,
// then command-owner completion. Keep this order and the owner-wait diagnostic
// assertion in the journey test synchronized if WaitForShutdown changes.
func (c *signaledShutdownContext) Done() <-chan struct{} {
	c.mu.Lock()
	c.doneCalls++
	if c.doneCalls == 3 {
		close(c.waiting)
	}
	c.mu.Unlock()
	return c.Context.Done()
}

func TestNativeZoomShortcutsPersistWailsViewportAndDrain(t *testing.T) {
	const fixtureRepositoryName = "Native Zoom Fixture"

	isolateConfigDir(t)
	repositoryPath, placedID := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	initial := service.Viewport{X: 23.5, Y: 155.25, Zoom: 0.08}
	if err := serviceAPI.SetViewport(repositoryPath, initial); err != nil {
		t.Fatal(err)
	}
	baseline := snapshotZoomJourney(t, repositoryPath)
	if placed := baseline.placements[placedID]; placed.w != 252.25 || placed.h != 164.75 {
		t.Fatalf("fixture stored placement size = %#v, want 252.25×164.75", placed)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	if desktop.workspace == nil {
		t.Fatal("opened native workspace is missing")
	}
	expectedRepository := desktop.workspace.Repository
	if expectedRepository.ID != repositoryPath || expectedRepository.Path != repositoryPath {
		t.Fatalf("opened repository identity = %#v, want canonical bootstrapped path %q", expectedRepository, repositoryPath)
	}
	if expectedRepository.Name != fixtureRepositoryName {
		t.Fatalf("opened repository name = %q, want fixture name %q", expectedRepository.Name, fixtureRepositoryName)
	}
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatalf("open Canvas page: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	tester.Frame()
	canvas := &zoomJourneyCanvas{}
	canvas.assert(t, desktop, tester, placedID, 40, 35, initial)
	writeScreenshot(t, "native-camera-zoom", tester.Image())

	want := pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyEqual, 1.2, 40, 35)
	if want.Zoom >= 0.1 {
		t.Fatalf("initial zoom below 0.1 was raised to the native minimum: got=%#v", want)
	}
	want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyMinus, 1/1.2, 40, 35)
	if want != initial {
		t.Fatalf("one zoom-in and zoom-out did not restore the full saved viewport: got=%#v want=%#v", want, initial)
	}
	for click := 0; click < 3; click++ {
		want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyMinus, 1/1.2, 40, 35)
	}
	if want.Zoom != 0.05 || want.X != initial.X || want.Y != initial.Y {
		t.Fatalf("zoom-out clamp did not match Wails bounds or preserve translation: %#v", want)
	}
	lowerClamp := want
	want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyMinus, 1/1.2, 40, 35)
	if want != lowerClamp {
		t.Fatalf("repeated zoom-out at the lower clamp changed the full viewport: got=%#v want=%#v", want, lowerClamp)
	}

	upper := service.Viewport{X: -42.5, Y: 150.75, Zoom: 3.9}
	desktop.changeCamera(upper)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, upper)
	canvas.assert(t, desktop, tester, placedID, 40, 35, upper)
	want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyEqual, 1.2, 40, 35)
	if want.Zoom != 4 || want.X != upper.X || want.Y != upper.Y {
		t.Fatalf("zoom-in clamp did not match Wails bounds or preserve translation: %#v", want)
	}
	upperClamp := want
	want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyEqual, 1.2, 40, 35)
	if want != upperClamp {
		t.Fatalf("repeated zoom-in at the upper clamp changed the full viewport: got=%#v want=%#v", want, upperClamp)
	}

	positiveOutOfRange := service.Viewport{X: upper.X, Y: upper.Y, Zoom: 6}
	desktop.changeCamera(positiveOutOfRange)
	awaitCurrentCamera(t, desktop, dispatcher, tester, serviceAPI, positiveOutOfRange)
	canvas.assert(t, desktop, tester, placedID, 40, 35, positiveOutOfRange)
	want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyMinus, 1/1.2, 40, 35)
	if want.Zoom != 4 || want.X == 0 || want.Y == 0 || want.X != positiveOutOfRange.X || want.Y != positiveOutOfRange.Y {
		t.Fatalf("zoom-out from saved positive out-of-range viewport did not clamp to 4: %#v", want)
	}
	want = pressAndAwaitZoom(t, desktop, dispatcher, tester, serviceAPI, canvas, placedID, ui.KeyMinus, 1/1.2, 40, 35)

	firstCameraID, intermediateCameraID, finalCameraID, finalSaveStarted, releaseRapidSave, releaseFinalSave :=
		queueRapidZoomInputs(t, desktop, tester, canvas, placedID, want)
	finalViewport := desktop.owner.CurrentCameraOutcome().Camera
	if firstCameraID == finalCameraID {
		t.Fatal("rapid zoom inputs did not accept a distinct final camera command")
	}
	// Exercise the command-owner Back barrier directly. The shell no
	// longer exposes Back from the active repository.
	desktop.backToRecent()
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	if navigationID == 0 {
		t.Fatal("Back did not accept a navigation command while the final camera save was held")
	}
	if desktop.workspace == nil || !desktop.loading {
		t.Fatalf("Back did not wait with the workspace mounted: loading=%t workspace=%#v", desktop.loading, desktop.workspace)
	}

	// Keep Back queued first behind the earlier save, then hold the distinct final save.
	releaseRapidSave()
	awaitCommand(t, desktop.owner, firstCameraID)
	if intermediateCameraID != 0 && intermediateCameraID != finalCameraID {
		awaitCommand(t, desktop.owner, intermediateCameraID)
	}
	awaitSignal(t, finalSaveStarted, "held final rapid camera save")
	if outcome, found := desktop.owner.Outcome(navigationID); found {
		t.Fatalf("Back completed before the final accepted viewport save: %#v", outcome)
	}
	releaseFinalSave()
	awaitCommand(t, desktop.owner, finalCameraID)
	awaitCommand(t, desktop.owner, navigationID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	backViewport := getStoredZoomViewport(t, serviceAPI, repositoryPath)
	finalOutcome, found := desktop.owner.Outcome(finalCameraID)
	if !found || finalOutcome.Status != commandSucceeded || backViewport != finalViewport {
		t.Fatalf("Back did not save the final accepted full viewport: got=%#v final=%#v outcome=%#v found=%t",
			backViewport, finalViewport, finalOutcome, found)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)

	if len(desktop.recent) != 1 {
		t.Fatalf("Recent repositories after Back = %#v, want only the zoom fixture", desktop.recent)
	}
	recentRepository := desktop.recent[0]
	if recentRepository.ID != expectedRepository.ID || recentRepository.Path != expectedRepository.Path ||
		recentRepository.Name != fixtureRepositoryName || recentRepository.Name != expectedRepository.Name ||
		recentRepository.ImageCount != 2 {
		t.Fatalf("Recent repository identity = %#v, want fixture %q matching the opened repository %#v with 2 images",
			recentRepository, fixtureRepositoryName, expectedRepository)
	}
	recentLabel := fmt.Sprintf("%s, %s, %d images, %s", recentRepository.Name, recentRepository.Path,
		recentRepository.ImageCount, recentRepository.OpenedAt)
	if err := tester.Click(recentLabel); err != nil {
		t.Fatalf("reopen repository after Back: %v; texts=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.ID != expectedRepository.ID ||
		desktop.workspace.Repository.Path != expectedRepository.Path {
		t.Fatalf("reopened repository identity = %#v, want same repository %#v", desktop.workspace, expectedRepository)
	}
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatalf("reopen Canvas page: %v", err)
	}
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Viewport != backViewport {
		t.Fatalf("reopened viewport = %#v; want full persisted viewport %#v", desktop.workspace, backViewport)
	}
	canvas.assert(t, desktop, tester, placedID, 40, 35, backViewport)

	closeSaveStarted, releaseCloseSave := installHeldZoomSave(t, desktop)
	tester.Key(ui.Cmd, ui.KeyMinus)
	tester.Frame()
	closeFirstID := desktop.cameraCommandID
	awaitSignal(t, closeSaveStarted, "held real close-drain camera save")
	closeFinal := zoomJourneyNext(backViewport, 1/1.2)
	tester.Key(ui.Cmd, ui.KeyMinus)
	tester.Frame()
	closeFinalID := desktop.cameraCommandID
	closeFinal = zoomJourneyNext(closeFinal, 1/1.2)
	canvas.assert(t, desktop, tester, placedID, 40, 35, closeFinal)
	if closeFinalID == 0 || closeFinalID == closeFirstID {
		t.Fatalf("close-drain zoom was not accepted after the held save: first=%d final=%d", closeFirstID, closeFinalID)
	}

	desktop.Close()
	desktop.stateMu.Lock()
	shutdownReady := desktop.shutdownReady
	noOwnerWorkDone := desktop.noOwnerWorkDone
	desktop.stateMu.Unlock()
	if shutdownReady == nil || noOwnerWorkDone == nil {
		t.Fatalf("Close did not publish shutdown readiness channels: ready=%v no-owner=%v", shutdownReady != nil, noOwnerWorkDone != nil)
	}
	awaitSignal(t, shutdownReady, "desktop shutdown readiness")
	awaitSignal(t, noOwnerWorkDone, "desktop non-owner work drain")
	desktop.stateMu.Lock()
	shutdownDone := desktop.shutdownDone
	desktop.stateMu.Unlock()
	if shutdownDone == nil {
		t.Fatal("Close did not publish the command-owner shutdown channel")
	}
	select {
	case <-shutdownDone:
		t.Fatal("command owner drained while the real camera save remained held")
	default:
	}

	shutdown := make(chan error, 1)
	shutdownWaiting := make(chan struct{})
	shutdownContext, cancelShutdown := context.WithCancel(context.Background())
	t.Cleanup(cancelShutdown)
	waitCtx := &signaledShutdownContext{Context: shutdownContext, waiting: shutdownWaiting}
	go func() { shutdown <- desktop.WaitForShutdown(waitCtx) }()
	awaitSignal(t, shutdownWaiting, "WaitForShutdown to enter its command-owner wait")
	cancelShutdown()
	select {
	case err := <-shutdown:
		if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "accepted native repository work may still be running") {
			t.Fatalf("shutdown wait at the held command-owner stage = %v, want canceled owner-wait diagnostic", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitForShutdown did not observe cancellation while the camera save was held")
	}
	releaseCloseSave()
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelDrain()
	if err := desktop.WaitForShutdown(drainCtx); err != nil {
		t.Fatalf("drain accepted camera saves on close: %v", err)
	}
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != closeFinal {
		t.Fatalf("final close-drained SQLite viewport = %#v, want %#v", got, closeFinal)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)

	// Start a fresh workspace from the real Recent list after closing the
	// original. This cannot reuse its in-memory camera or command owner.
	reopened := NewDesktop(nil)
	reopenDispatch := newQueuedDispatcher()
	reopened.attachDispatcher(reopenDispatch)
	t.Cleanup(func() { closeDesktopAndWait(t, reopened) })
	reopenTester := ui.NewTester(reopened.View, float32(1200), float32(800))
	reopenTester.Frame()
	if len(reopened.recent) != 1 {
		t.Fatalf("fresh window Recent list did not retain the zoom repository: %#v", reopened.recent)
	}
	restored := reopened.recent[0]
	label := fmt.Sprintf("%s, %s, %d images, %s", restored.Name, restored.Path, restored.ImageCount, restored.OpenedAt)
	if err := reopenTester.Click(label); err != nil {
		t.Fatalf("reopen from the fresh window's Recent list: %v", err)
	}
	awaitDesktopLoad(t, reopened, reopenDispatch)
	reopenTester.Frame()
	reopenTester.Frame()
	if reopened.owner == desktop.owner || reopened.workspace == nil || !reopened.workspace.ViewportSaved ||
		reopened.workspace.Repository.Path != repositoryPath || reopened.workspace.Viewport != closeFinal {
		t.Fatalf("fresh window did not open the close-drained viewport: workspace=%#v want=%#v", reopened.workspace, closeFinal)
	}
	(&zoomJourneyCanvas{}).assert(t, reopened, reopenTester, placedID, 40, 35, closeFinal)
}
