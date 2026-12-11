package nativeui

import (
	"bytes"
	"context"
	"image"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestSuccessfulBackCommitRejectsQueuedPreviewCallback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, sourceID, derivedID := newRelationshipPreviewJourney(t)
	drainQueuedUpdates(dispatcher)
	lookupReady := make(chan service.PreviewResult, 2)
	var derivedLookups int
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			derivedLookups++
			lookupReady <- result
		}
		return result, err
	}
	enterRelationshipPreviewLifecycle(t, tester, desktop, derivedID)
	awaitReadyPreviewResult(t, lookupReady)
	firstCallback := awaitQueuedCallback(t, dispatcher, "first preview result")
	firstCallback()
	if desktop.previewStatus.Kind != previewViewReady {
		t.Fatalf("preview callback before Back did not commit: %#v", desktop.previewStatus)
	}
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	clickCanvasAsset(t, tester, desktop, sourceID, "source.png")
	enterRelationshipPreviewLifecycle(t, tester, desktop, derivedID)
	awaitReadyPreviewResult(t, lookupReady)
	latePreviewCallback := awaitQueuedCallback(t, dispatcher, "second preview result")
	if derivedLookups != 2 {
		t.Fatalf("derived preview requests = %d, want two independently published requests", derivedLookups)
	}
	desktop.backToRecent()
	navigationID := desktop.activeID
	awaitCommand(t, desktop.owner, navigationID)
	navigationCallback := awaitQueuedCallback(t, dispatcher, "successful Back result")
	navigationCallback()
	if desktop.workspace != nil || desktop.selectedID != 0 || desktop.previewStatus.Kind == previewViewReady {
		t.Fatalf("successful Back did not commit Recent state: workspace=%#v selection=%d preview=%#v",
			desktop.workspace, desktop.selectedID, desktop.previewStatus)
	}
	latePreviewCallback()
	if desktop.workspace != nil || desktop.selectedID != 0 || desktop.previewStatus.Kind == previewViewReady {
		t.Fatalf("queued preview callback committed after Back: workspace=%#v selection=%d preview=%#v",
			desktop.workspace, desktop.selectedID, desktop.previewStatus)
	}
}

func TestCloseFencesQueuedPreviewCallbackBeforeCommit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	drainQueuedUpdates(dispatcher)
	lookupReady := make(chan service.PreviewResult, 1)
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
		}
		return result, err
	}
	enterRelationshipPreviewLifecycle(t, tester, desktop, derivedID)
	awaitReadyPreviewResult(t, lookupReady)
	callback := awaitQueuedCallback(t, dispatcher, "preview result before Close")
	if desktop.previewStatus.Kind == previewViewReady {
		t.Fatal("preview result committed before the queued callback was released")
	}
	statusBeforeClose := desktop.previewStatus
	var pixelsBeforeClose []byte
	if desktop.previewPixels != nil {
		pixelsBeforeClose = append([]byte(nil), desktop.previewPixels.Pix...)
	}
	desktop.Close()
	callback()
	if desktop.previewStatus != statusBeforeClose || !bytes.Equal(pixelsBeforeClose, previewPixelBytes(desktop.previewPixels)) {
		t.Fatalf("preview callback committed after Close: status=%#v want %#v", desktop.previewStatus, statusBeforeClose)
	}
}

func previewPixelBytes(pixels *image.RGBA) []byte {
	if pixels == nil {
		return nil
	}
	return pixels.Pix
}

func TestCloseAfterPreviewCallbackCommitPreservesCommittedState(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is verified on Linux")
	}
	desktop, dispatcher, tester, _, _, derivedID := newRelationshipPreviewJourney(t)
	drainQueuedUpdates(dispatcher)
	lookupReady := make(chan service.PreviewResult, 1)
	realLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result, err := realLookup(ctx, session, request)
		if request.ImageID == derivedID {
			lookupReady <- result
		}
		return result, err
	}
	enterRelationshipPreviewLifecycle(t, tester, desktop, derivedID)
	awaitReadyPreviewResult(t, lookupReady)
	callback := awaitQueuedCallback(t, dispatcher, "preview result before Close")
	callback()
	if desktop.previewStatus.Kind != previewViewReady || desktop.previewBitmap == nil {
		t.Fatalf("preview callback before Close did not commit: bitmap=%v status=%#v", desktop.previewBitmap != nil, desktop.previewStatus)
	}
	desktop.Close()
	if desktop.previewStatus.Kind != previewViewReady {
		t.Fatalf("Close changed the committed preview status: %#v", desktop.previewStatus)
	}
}

func awaitReadyPreviewResult(t *testing.T, results <-chan service.PreviewResult) {
	t.Helper()
	select {
	case result := <-results:
		if result.Outcome != service.PreviewReady || result.Image == nil {
			t.Fatalf("real cached preview was not ready: %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real cached preview did not finish")
	}
}

func awaitQueuedCallback(t *testing.T, dispatcher *queuedDispatcher, description string) func() {
	t.Helper()
	select {
	case callback := <-dispatcher.updates:
		return callback
	case <-time.After(5 * time.Second):
		t.Fatalf("%s was not queued on the UI dispatcher", description)
		return nil
	}
}

func drainQueuedUpdates(dispatcher *queuedDispatcher) {
	for {
		select {
		case update := <-dispatcher.updates:
			update()
		default:
			return
		}
	}
}

// The Wails Canvas has no legacy standalone preview or Recent control. This
// harness enters the retained reducer to test owner/worker publication order;
// mounted relationship, preview and hosted window routes are covered separately.
func enterRelationshipPreviewLifecycle(t *testing.T, tester *ui.Tester, desktop *Desktop, id int64) {
	t.Helper()
	desktop.runOnUI(func() {
		action := desktop.relationshipNavigationActionOnUI()
		if action == nil {
			t.Fatal("relationship preview reducer unavailable")
		}
		action(id)
	})
	tester.Frame()
	if desktop.page != assetsPage || desktop.selectedID != id {
		t.Fatalf("retained preview reducer did not select %d: page=%v selected=%d", id, desktop.page, desktop.selectedID)
	}
}
