package nativeui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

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
	privatePath := filepath.Join(t.TempDir(), "private-board", "secret.png")
	pathErr := errors.Join(os.ErrPermission, fmt.Errorf("open %s: permission denied", privatePath))
	desktop.preview.openSession = func(path string) (*service.PreviewSession, error) {
		return service.OpenPreviewSessionWithHooks(path, service.PreviewSessionHooks{
			AfterClose: func() error { return pathErr },
		})
	}
	desktop.preview.lookup = func(_ context.Context, _ *service.PreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		started <- request.ImageID
		err := pathErr
		if request.ImageID == 1 {
			<-releaseStale
		}
		if request.ImageID == 32 {
			<-releaseClose
		}
		return service.PreviewResult{
			ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo,
			RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewFailed, CleanupFailed: request.ImageID == 1 || request.ImageID == 32,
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

	var logs bytes.Buffer
	previousWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousWriter) })
	var reporters sync.WaitGroup
	for index := range 64 {
		reporters.Add(1)
		go func(index int) {
			defer reporters.Done()
			desktop.preview.recordDiagnostic(previewDiagnosticLookup, pathErr, false)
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
	if summary.diagnostics.totalFailures != 97 {
		t.Fatalf("aggregate diagnostic count = %d, want 97 (32 lookup + 64 concurrent + one session-close failure)", summary.diagnostics.totalFailures)
	}
	if summary.diagnostics.cleanupFailures != 2 || summary.diagnostics.sessionCloseFailures != 1 || summary.diagnostics.byCategory[previewErrorPermission] != 97 {
		t.Fatalf("diagnostic categories = %+v; want two cleanup, one session close, and 97 permission failures", summary.diagnostics)
	}
	if !strings.HasPrefix(shutdownErr.Error(), "native preview shutdown failures: session_close=1") {
		t.Fatalf("critical session-close failure was not prioritized in shutdown summary: %v", shutdownErr)
	}
	if strings.Contains(shutdownErr.Error(), privatePath) || strings.Contains(logs.String(), privatePath) {
		t.Fatalf("private path leaked: result=%q log=%q", shutdownErr, logs.String())
	}
	if size := int(unsafe.Sizeof(summary.diagnostics)); size > 128 {
		t.Fatalf("diagnostics retained %d bytes, expected fixed bounded summary", size)
	}
}
