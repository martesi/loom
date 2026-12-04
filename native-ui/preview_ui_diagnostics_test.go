package nativeui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"loom/internal/service"
)

func TestDesktopPreviewBoundsFailureDiagnosticsAcrossStaleAndClose(t *testing.T) {
	repoPath, _, _ := seedCachedPreviewRepository(t, "bounded preview diagnostics")
	assets := make([]service.LibraryRow, 32)
	for index := range assets {
		id := int64(index + 1)
		name := fmt.Sprintf("asset-%02d.png", id)
		assets[index] = service.LibraryRow{ID: id, FileName: name, FilePath: filepath.Join(repoPath, name)}
	}
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, assets)
	releaseStale := make(chan struct{})
	releaseClose := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-releaseStale:
		default:
			close(releaseStale)
		}
		select {
		case <-releaseClose:
		default:
			close(releaseClose)
		}
	})
	started := make(chan int64, len(assets))
	staleCleanupErr := errors.New("superseded preview cleanup failure")
	closeCleanupErr := errors.New("closing preview cleanup failure")
	desktop.preview.lookup = func(_ context.Context, _ *service.PreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		started <- request.ImageID
		err := fmt.Errorf("synthetic preview failure for asset %d", request.ImageID)
		if request.ImageID == 1 {
			<-releaseStale
			err = staleCleanupErr
		}
		if request.ImageID == 32 {
			<-releaseClose
			err = closeCleanupErr
		}
		return service.PreviewResult{
			ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo,
			RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewFailed,
		}, err
	}

	clickAsset := func(id int64) {
		t.Helper()
		desktop.selectAsset(id)
		tester.Frame()
	}
	clickAsset(1)
	if got := awaitPreviewStart(t, started); got != 1 {
		t.Fatalf("initial preview request = %d, want 1", got)
	}
	clickAsset(2)
	close(releaseStale)
	if got := awaitPreviewStart(t, started); got != 2 {
		t.Fatalf("post-supersession preview request = %d, want 2", got)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewFailed)
	for id := int64(3); id <= 31; id++ {
		clickAsset(id)
		if got := awaitPreviewStart(t, started); got != id {
			t.Fatalf("preview request = %d, want %d", got, id)
		}
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewFailed)
	}

	concurrentDiagnostic := errors.New("parallel preview diagnostic")
	var reporters sync.WaitGroup
	for index := range 64 {
		reporters.Add(1)
		go func(index int) {
			defer reporters.Done()
			desktop.preview.recordDiagnostic(fmt.Errorf("parallel failure %d: %w", index, concurrentDiagnostic))
		}(index)
	}
	reporters.Wait()

	clickAsset(32)
	if got := awaitPreviewStart(t, started); got != 32 {
		t.Fatalf("closing preview request = %d, want 32", got)
	}
	desktop.Close()
	close(releaseClose)
	select {
	case <-desktop.preview.done:
	case <-time.After(2 * time.Second):
		t.Fatal("preview controller did not drain after close")
	}
	shutdownErr := desktop.preview.wait(context.Background())
	var summary previewShutdownError
	if !errors.As(shutdownErr, &summary) {
		t.Fatalf("shutdown error = %T %v, want bounded preview diagnostic summary", shutdownErr, shutdownErr)
	}
	if summary.count != 96 {
		t.Fatalf("aggregate diagnostic count = %d, want 96 (32 lookup failures + 64 concurrent failures)", summary.count)
	}
	if got := len(summary.retained); got != maxPreviewDiagnosticsRetained {
		t.Fatalf("retained diagnostics = %d, want bounded cap %d", got, maxPreviewDiagnosticsRetained)
	}
	if !errors.Is(shutdownErr, staleCleanupErr) || !errors.Is(shutdownErr, closeCleanupErr) || !errors.Is(shutdownErr, concurrentDiagnostic) {
		t.Fatalf("summary lost representative stale, close, or concurrent cause: %v", shutdownErr)
	}
}
