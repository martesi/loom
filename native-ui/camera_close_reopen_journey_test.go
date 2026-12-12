package nativeui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCameraCloseReopenDrainsAcceptedSavesIntoFreshDesktop(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath, placedID := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	initial := service.Viewport{X: 12.5, Y: -8.25, Zoom: 0.9}
	if err := serviceAPI.SetViewport(repositoryPath, initial); err != nil {
		t.Fatal(err)
	}
	baseline := snapshotZoomJourney(t, repositoryPath)

	desktop, _, tester := openCameraCloseReopenCanvas(t, repositoryPath)
	openedRepository := desktop.workspace.Repository
	if openedRepository.ID != repositoryPath || openedRepository.Path != repositoryPath ||
		openedRepository.Name != "Native Zoom Fixture" {
		t.Fatalf("opened repository identity = %#v, want ID and Path %q, Name %q",
			openedRepository, repositoryPath, "Native Zoom Fixture")
	}
	canvas := &zoomJourneyCanvas{}
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, 40, 35, initial)

	started, release := installHeldZoomSave(t, desktop)
	first := service.Viewport{X: 38.25, Y: -17.5, Zoom: 1.3}
	desktop.changeCamera(first)
	firstID := desktop.cameraCommandID
	awaitSignal(t, started, "held real SetViewport during Close")
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, 40, 35, first)

	final := service.Viewport{X: -64.75, Y: 43.5, Zoom: 1.85}
	desktop.changeCamera(final)
	finalID := desktop.cameraCommandID
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, 40, 35, final)
	if firstID == 0 || finalID == 0 || firstID == finalID {
		t.Fatalf("distinct camera views were not accepted: first=%d final=%d", firstID, finalID)
	}
	if current := desktop.owner.CurrentCameraOutcome(); current.Camera != final {
		t.Fatalf("latest accepted camera = %#v, want final pre-close viewport %#v", current.Camera, final)
	}

	desktop.Close()
	waitResult, waiting, cancel := beginCameraCloseReopenShutdown(desktop)
	defer cancel()
	awaitSignal(t, waiting, "WaitForShutdown to reach accepted-work wait")
	assertCameraShutdownBlocked(t, waitResult, "held SetViewport")
	release()
	if err := awaitCameraShutdown(t, waitResult); err != nil {
		t.Fatalf("drain accepted camera saves on Close: %v", err)
	}
	for _, id := range []uint64{firstID, finalID} {
		outcome, found := desktop.owner.Outcome(id)
		if !found || outcome.Status != commandSucceeded {
			t.Fatalf("camera command %d outcome = %#v found=%t, want succeeded", id, outcome, found)
		}
	}
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != final {
		t.Fatalf("close-drained SQLite viewport = %#v, want final accepted viewport %#v", got, final)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)

	fresh, _, freshTester := openCameraCloseReopenCanvas(t, repositoryPath)
	if got := fresh.workspace.Repository; got.ID != openedRepository.ID || got.Path != openedRepository.Path || got.Name != openedRepository.Name {
		t.Fatalf("fresh Desktop repository identity = %#v, want ID/Path/Name from first Desktop %#v", got, openedRepository)
	}
	if fresh.workspace.Viewport != final || !fresh.workspace.ViewportSaved {
		t.Fatalf("fresh Desktop viewport = %#v saved=%t, want saved viewport %#v",
			fresh.workspace.Viewport, fresh.workspace.ViewportSaved, final)
	}
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != final {
		t.Fatalf("fresh Desktop SQLite viewport = %#v, want %#v", got, final)
	}
	freshTester.Frame()
	canvas.assert(t, fresh, freshTester, placedID, 40, 35, final)
	writeScreenshot(t, "camera-close-reopen-restored", freshTester.Image())
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)
}

func TestCameraCloseReopenFailedSaveKeepsLastDurableViewport(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath, placedID := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	durable := service.Viewport{X: 27.25, Y: -31.5, Zoom: 1.4}
	if err := serviceAPI.SetViewport(repositoryPath, durable); err != nil {
		t.Fatal(err)
	}
	baseline := snapshotZoomJourney(t, repositoryPath)

	desktop, dispatcher, tester := openCameraCloseReopenCanvas(t, repositoryPath)
	if opened := desktop.workspace.Repository; opened.ID != repositoryPath || opened.Path != repositoryPath || opened.Name != "Native Zoom Fixture" {
		t.Fatalf("opened repository identity = %#v, want ID and Path %q, Name %q", opened, repositoryPath, "Native Zoom Fixture")
	}
	canvas := &zoomJourneyCanvas{}
	tester.Frame()
	canvas.assert(t, desktop, tester, placedID, 40, 35, durable)
	drainCameraDispatcher(t, dispatcher)
	if queued := len(dispatcher.updates); queued != 0 {
		t.Fatalf("dispatcher had %d stale callbacks before the camera save", queued)
	}
	armed := service.Viewport{X: 18.5, Y: 26.25, Zoom: 1.15}
	desktop.changeCamera(armed)
	armedID := desktop.cameraCommandID
	if armedID == 0 {
		t.Fatal("could not arm a real camera-completion notice before Close")
	}
	awaitCommand(t, desktop.owner, armedID)
	if outcome, found := desktop.owner.Outcome(armedID); !found || outcome.Status != commandSucceeded {
		t.Fatalf("arming camera command outcome = %#v found=%t, want succeeded", outcome, found)
	}
	// Leave a real owner completion notice queued across Close. Its wake reads
	// the latest camera outcome when drained, after the held failure completes.
	awaitQueuedCameraCompletionNotice(t, dispatcher)
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != armed {
		t.Fatalf("arming camera save = %#v, want durable viewport %#v", got, armed)
	}
	durable = armed

	started, release := installHeldZoomSave(t, desktop)
	failed := service.Viewport{X: -19.75, Y: 54.25, Zoom: 0}
	desktop.changeCamera(failed)
	commandID := desktop.cameraCommandID
	if commandID == 0 {
		t.Fatal("invalid camera view was not accepted before Close")
	}
	awaitSignal(t, started, "held real failing SetViewport during Close")
	desktop.Close()
	waitResult, waiting, cancel := beginCameraCloseReopenShutdown(desktop)
	defer cancel()
	awaitSignal(t, waiting, "WaitForShutdown to reach accepted-work wait")
	assertCameraShutdownBlocked(t, waitResult, "held failing SetViewport")
	if queued := len(dispatcher.updates); queued == 0 {
		t.Fatal("no owner completion callback remained queued across Close")
	}
	release()
	shutdownErr := awaitCameraShutdown(t, waitResult)
	if shutdownErr == nil || !strings.Contains(shutdownErr.Error(), "accepted repository command") ||
		!strings.Contains(shutdownErr.Error(), "invalid viewport") {
		t.Fatalf("shutdown error = %v, want the accepted real SetViewport failure", shutdownErr)
	}
	outcome, found := desktop.owner.Outcome(commandID)
	if !found || outcome.Status != commandFailed || outcome.Err == nil || !strings.Contains(outcome.Err.Error(), "invalid viewport") {
		t.Fatalf("failed camera command outcome = %#v found=%t, want accepted invalid-viewport failure", outcome, found)
	}
	if drained := drainCameraDispatcher(t, dispatcher); drained == 0 {
		t.Fatal("did not drain the queued owner completion callback after shutdown")
	}
	if queued := len(dispatcher.updates); queued != 0 {
		t.Fatalf("%d callbacks remained after draining the closed Desktop dispatcher", queued)
	}
	if desktop.cameraStatus != "Saving camera…" {
		t.Fatalf("closed Desktop published stale camera status: %q", desktop.cameraStatus)
	}
	// The accepted invalid view failed before persistence. Only the prior durable
	// viewport is expected to survive reopening.
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != durable {
		t.Fatalf("failed camera save changed durable SQLite viewport: got=%#v want=%#v", got, durable)
	}
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)

	fresh, _, freshTester := openCameraCloseReopenCanvas(t, repositoryPath)
	if fresh.workspace.Repository.ID != desktop.workspace.Repository.ID ||
		fresh.workspace.Repository.Path != desktop.workspace.Repository.Path ||
		fresh.workspace.Repository.Name != desktop.workspace.Repository.Name {
		t.Fatalf("fresh Desktop repository identity = %#v, want original %#v",
			fresh.workspace.Repository, desktop.workspace.Repository)
	}
	if fresh.workspace.Viewport != durable || !fresh.workspace.ViewportSaved {
		t.Fatalf("fresh Desktop viewport = %#v saved=%t, want prior durable viewport %#v",
			fresh.workspace.Viewport, fresh.workspace.ViewportSaved, durable)
	}
	if got := getStoredZoomViewport(t, serviceAPI, repositoryPath); got != durable {
		t.Fatalf("reopened SQLite viewport = %#v, want prior durable viewport %#v", got, durable)
	}
	freshTester.Frame()
	canvas.assert(t, fresh, freshTester, placedID, 40, 35, durable)
	writeScreenshot(t, "camera-close-reopen-failed-save", freshTester.Image())
	assertZoomJourneyUnchanged(t, repositoryPath, baseline)
}

func openCameraCloseReopenCanvas(t *testing.T, repositoryPath string) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	if desktop.workspace == nil {
		t.Fatal("real repository navigation did not mount a workspace")
	}
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	tester.Frame()
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatalf("switch to Canvas through MyGo Tester: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	return desktop, dispatcher, tester
}

func awaitQueuedCameraCompletionNotice(t *testing.T, dispatcher *queuedDispatcher) {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer timer.Stop()
	defer ticker.Stop()
	for len(dispatcher.updates) == 0 {
		select {
		case <-timer.C:
			t.Fatal("owner did not queue the completed camera notice")
		case <-ticker.C:
		}
	}
}

func drainCameraDispatcher(t *testing.T, dispatcher *queuedDispatcher) int {
	t.Helper()
	drained := 0
	for {
		select {
		case update := <-dispatcher.updates:
			update()
			drained++
		default:
			return drained
		}
	}
}

func beginCameraCloseReopenShutdown(desktop *Desktop) (<-chan error, <-chan struct{}, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	waiting := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- desktop.WaitForShutdown(&signaledShutdownContext{Context: ctx, waiting: waiting})
	}()
	return result, waiting, cancel
}

func assertCameraShutdownBlocked(t *testing.T, result <-chan error, label string) {
	t.Helper()
	select {
	case err := <-result:
		t.Fatalf("WaitForShutdown returned before %s was released: %v", label, err)
	case <-time.After(100 * time.Millisecond):
	}
}

func awaitCameraShutdown(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("WaitForShutdown did not complete after the held camera save was released")
		return nil
	}
}
