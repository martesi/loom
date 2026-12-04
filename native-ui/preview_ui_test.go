package nativeui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/webp"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestDesktopAssetsShowsPreseededCachedWebP(t *testing.T) {
	repoPath, asset, cachePath := seedCachedPreviewRepository(t, "cached preview pixels")
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	label := fmt.Sprintf("%s, %s, 1 image, Opened just now", filepath.Base(repoPath), repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("preseeded cache missing: %v", err)
	}
	assetLabel := fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)
	if err := tester.Click(assetLabel); err != nil {
		t.Fatalf("select asset %q from %q: %v", assetLabel, tester.Texts(), err)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	shot := tester.Image()
	decoded, err := webp.Decode(bytes.NewReader(mustPreviewFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	if !containsPreviewPixel(shot, decoded) {
		writeScreenshot(t, "workspace-cached-preview-missing-pixels", shot)
		t.Fatal("Assets detail pane did not render pixels from the preseeded cached WebP")
	}
	writeScreenshot(t, "workspace-cached-preview", shot)

	bitmap := desktop.previewBitmap
	if bitmap == nil {
		t.Fatal("window preview bitmap was not allocated")
	}
	if w, h := bitmap.Size(); w != previewBitmapSide || h != previewBitmapSide {
		t.Fatalf("preview bitmap dimensions changed to %dx%d", w, h)
	}
	if len(desktop.previewPixels.Pix) != previewBitmapSide*previewBitmapSide*4 {
		t.Fatalf("preview RGBA storage = %d bytes", len(desktop.previewPixels.Pix))
	}
}

func TestDesktopAssetsShowsCacheMissWithoutGenerating(t *testing.T) {
	repoPath, asset, cachePath := seedCachedPreviewRepository(t, "cache miss no generation")
	if err := os.Remove(cachePath); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	label := fmt.Sprintf("%s, %s, 1 image, Opened just now", filepath.Base(repoPath), repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatal(err)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewMiss)
	if !tester.HasText("No cached preview is available. This view does not generate previews.") {
		t.Fatalf("cache miss state missing: %q", tester.Texts())
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("cache miss path was generated or replaced: %v", err)
	}
}

func TestDesktopPreviewTypedOutcomesAndUnsupportedPlatform(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "typed preview outcomes")
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, []service.LibraryRow{{
		ID: asset.ID, FileName: filepath.Base(asset.FilePath), FilePath: asset.FilePath,
	}})
	var calls atomic.Int32
	outcomes := []service.PreviewOutcome{service.PreviewBusy, service.PreviewFailed, service.PreviewMiss}
	desktop.preview.lookup = func(_ context.Context, _ *service.PreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		index := int(calls.Add(1) - 1)
		outcome := outcomes[min(index, len(outcomes)-1)]
		return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, RequestID: request.RequestID, Version: request.Version, Outcome: outcome}, errors.New("synthetic preview diagnostic")
	}
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatal(err)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewBusy)
	if !tester.HasText("The cached preview is busy. Switch assets and return here to retry.") {
		t.Fatalf("busy message missing: %q", tester.Texts())
	}
	for _, want := range []previewViewKind{previewViewFailed, previewViewMiss} {
		if err := tester.Click("Canvas"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if err := tester.Click("Assets"); err != nil {
			t.Fatal(err)
		}
		waitDesktopPreview(t, desktop, dispatcher, tester, want)
		if want == previewViewFailed && !tester.HasText("The cached preview could not be read.") {
			t.Fatalf("failure message missing: %q", tester.Texts())
		}
		if want == previewViewMiss && !tester.HasText("No cached preview is available. This view does not generate previews.") {
			t.Fatalf("miss message missing: %q", tester.Texts())
		}
	}
	if kind, supported := previewPlatformState("windows"); supported || kind != previewViewUnsupported {
		t.Fatalf("unsupported platform state = %d, %t", kind, supported)
	}
	desktop.applyPreview(previewIdentity{repository: repoPath, imageID: asset.ID}, service.PreviewResult{}, nil, previewViewUnsupported)
	tester.Frame()
	if !tester.HasText("Cached previews are unavailable on this platform.") {
		t.Fatalf("unsupported-platform message missing: %q", tester.Texts())
	}
}

func TestPreviewBitmapIsReusedAndLetterboxed(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "fixed preview bitmap")
	desktop, _, _ := newPreviewPaneHarness(t, repoPath, nil)
	desktop.selectedID = asset.ID
	desktop.ensurePreviewBitmap()
	bitmap, buffer := desktop.previewBitmap, desktop.previewPixels
	first := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for i := 0; i < len(first.Pix); i += 4 {
		first.Pix[i], first.Pix[i+1], first.Pix[i+2], first.Pix[i+3] = 220, 30, 45, 255
	}
	desktop.applyPreview(previewIdentity{repository: repoPath, imageID: asset.ID}, service.PreviewResult{Image: first}, nil, previewViewReady)
	if got := buffer.RGBAAt(10, 10); got.A != 0 {
		t.Fatalf("wide image did not keep top letterbox clear: %v", got)
	}
	if got := buffer.RGBAAt(10, previewBitmapSide/2); got.R < 200 || got.G > 60 || got.B > 70 || got.A != 255 {
		t.Fatalf("wide image center pixel = %v", got)
	}
	second := image.NewRGBA(image.Rect(0, 0, 10, 20))
	for i := 0; i < len(second.Pix); i += 4 {
		second.Pix[i], second.Pix[i+1], second.Pix[i+2], second.Pix[i+3] = 20, 190, 55, 255
	}
	desktop.applyPreview(previewIdentity{repository: repoPath, imageID: asset.ID}, service.PreviewResult{Image: second}, nil, previewViewReady)
	if desktop.previewBitmap != bitmap || desktop.previewPixels != buffer {
		t.Fatal("preview replaced its per-window bitmap or RGBA buffer")
	}
	if w, h := bitmap.Size(); w != previewBitmapSide || h != previewBitmapSide || len(buffer.Pix) != previewBitmapSide*previewBitmapSide*4 {
		t.Fatalf("preview storage changed: %dx%d, %d bytes", w, h, len(buffer.Pix))
	}
	if got := buffer.RGBAAt(10, 10); got.A != 0 {
		t.Fatalf("tall image did not keep left letterbox clear: %v", got)
	}
	if got := buffer.RGBAAt(previewBitmapSide/2, previewBitmapSide/2); got.G < 160 || got.R > 60 || got.B > 80 || got.A != 255 {
		t.Fatalf("tall image center pixel = %v", got)
	}
}

func TestDesktopPreviewCoalescesRapidSelectionAndRejectsStaleCallback(t *testing.T) {
	repoPath, _, _ := seedCachedPreviewRepository(t, "rapid preview selection")
	assets := []service.LibraryRow{
		{ID: 101, FileName: "one.png", FilePath: "one.png"},
		{ID: 202, FileName: "two.png", FilePath: "two.png"},
		{ID: 303, FileName: "three.png", FilePath: "three.png"},
	}
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, assets)
	started := make(chan int64, 4)
	release := make(chan struct{})
	var calls, active, maximum atomic.Int32
	desktop.preview.lookup = func(_ context.Context, _ *service.PreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
		}
		call := calls.Add(1)
		started <- request.ImageID
		if call == 1 {
			<-release // model a decoder that completes after cancellation
		}
		return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewMiss}, os.ErrNotExist
	}
	if err := tester.Click("one.png · 101"); err != nil {
		t.Fatal(err)
	}
	if got := awaitPreviewStart(t, started); got != 101 {
		t.Fatalf("first request image = %d", got)
	}
	if err := tester.Click("two.png · 202"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("three.png · 303"); err != nil {
		t.Fatal(err)
	}
	if queued := len(dispatcher.updates); queued != 0 {
		t.Fatalf("callback queued before delayed lookup completed: %d", queued)
	}
	close(release)
	if got := awaitPreviewStart(t, started); got != 303 {
		t.Fatalf("coalesced request image = %d, want latest selection 303", got)
	}
	waitForQueuedPreview(t, dispatcher)
	if queued := len(dispatcher.updates); queued != 1 {
		t.Fatalf("pending callback count = %d, want one", queued)
	}
	if err := tester.Click("two.png · 202"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || len(dispatcher.updates) != 1 {
		t.Fatalf("work advanced past pending callback: calls=%d queued=%d", calls.Load(), len(dispatcher.updates))
	}
	awaitUpdate(t, dispatcher)()
	tester.Frame()
	if desktop.previewStatus.Kind == previewViewMiss {
		t.Fatal("stale result for image 303 was published after selecting image 202")
	}
	if got := awaitPreviewStart(t, started); got != 202 {
		t.Fatalf("latest request image = %d, want 202", got)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewMiss)
	if calls.Load() != 3 || maximum.Load() != 1 || len(dispatcher.updates) > 1 {
		t.Fatalf("preview bounds: calls=%d max-active=%d pending=%d", calls.Load(), maximum.Load(), len(dispatcher.updates))
	}
	if bitmap := desktop.previewBitmap; bitmap == nil {
		t.Fatal("fixed preview bitmap missing")
	} else if w, h := bitmap.Size(); w != previewBitmapSide || h != previewBitmapSide || len(desktop.previewPixels.Pix) != previewBitmapSide*previewBitmapSide*4 {
		t.Fatalf("fixed bitmap changed: %dx%d, retained=%d bytes", w, h, len(desktop.previewPixels.Pix))
	}
}

func TestDesktopPreviewBackAndCloseDrainDelayedCompletion(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "preview close drain")
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, []service.LibraryRow{{
		ID: asset.ID, FileName: filepath.Base(asset.FilePath), FilePath: asset.FilePath,
	}})
	secondPath := filepath.Join(t.TempDir(), "second repository")
	if err := os.MkdirAll(secondPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(secondPath, "second.png"), color.RGBA{R: 180, G: 60, B: 90, A: 255})
	secondRepo, err := repoapp.New(nil).Open(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan int32, 4)
	releaseBack := make(chan struct{})
	releaseClose := make(chan struct{})
	var releaseBackOnce, releaseCloseOnce sync.Once
	releaseOld := func() { releaseBackOnce.Do(func() { close(releaseBack) }) }
	releaseWindowClose := func() { releaseCloseOnce.Do(func() { close(releaseClose) }) }
	t.Cleanup(func() {
		releaseOld()
		releaseWindowClose()
	})
	var calls atomic.Int32
	desktop.preview.lookup = func(_ context.Context, _ *service.PreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		call := calls.Add(1)
		started <- call
		switch call {
		case 1:
			<-releaseBack // completes late after Back and a repository switch
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewReady, Image: image.NewUniform(color.RGBA{R: 240, A: 255})}, nil
		case 2:
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewMiss}, os.ErrNotExist
		default:
			<-releaseClose // completion is delayed while the window closes
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewReady, Image: image.NewUniform(color.RGBA{R: 20, A: 255})}, nil
		}
	}
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatal(err)
	}
	if got := awaitPreviewCall(t, started); got != 1 {
		t.Fatalf("first preview call = %d", got)
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatal(err)
	}
	if desktop.workspace != nil {
		t.Fatal("Back did not leave the workspace")
	}
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	tester.Frame()
	secondLabel := fmt.Sprintf("%s, %s, %d images, Opened just now", secondRepo.Name, secondRepo.Path, secondRepo.ImageCount)
	if err := tester.Click(secondLabel); err != nil {
		t.Fatalf("open second repository: %v; recents=%q", err, tester.Texts())
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != secondRepo.Path || len(desktop.workspace.Assets) != 1 {
		t.Fatalf("second workspace not loaded: %#v", desktop.workspace)
	}
	secondAsset := desktop.workspace.Assets[0]
	if err := tester.Click(fmt.Sprintf("%s · %d", secondAsset.FileName, secondAsset.ID)); err != nil {
		t.Fatal(err)
	}
	releaseOld()
	if got := awaitPreviewCall(t, started); got != 2 {
		t.Fatalf("second-repository preview call = %d", got)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewMiss)
	if desktop.workspace.Repository.Path != secondRepo.Path || desktop.previewStatus.Kind != previewViewMiss {
		t.Fatal("late first-repository completion replaced the second repository state")
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if got := awaitPreviewCall(t, started); got != 3 {
		t.Fatalf("third preview call = %d", got)
	}
	desktop.Close()
	select {
	case <-desktop.preview.done:
		t.Fatal("close blocked/did not wait for delayed lookup before release")
	default:
	}
	releaseWindowClose()
	select {
	case <-desktop.preview.done:
	case <-time.After(2 * time.Second):
		t.Fatal("preview session did not drain after close")
	}
}

func newPreviewPaneHarness(t *testing.T, repoPath string, assets []service.LibraryRow) (*Desktop, *ui.Tester, *queuedDispatcher) {
	t.Helper()
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: repoPath}, Assets: assets, Canvas: &service.CanvasData{}, Viewport: service.Viewport{Zoom: 1}}
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.setRepository(repoPath)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	return desktop, tester, dispatcher
}

func awaitPreviewStart(t *testing.T, started <-chan int64) int64 {
	t.Helper()
	select {
	case id := <-started:
		return id
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for preview lookup")
		return 0
	}
}

func awaitPreviewCall(t *testing.T, started <-chan int32) int32 {
	t.Helper()
	select {
	case call := <-started:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for preview call")
		return 0
	}
}

func waitForQueuedPreview(t *testing.T, dispatcher *queuedDispatcher) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for len(dispatcher.updates) == 0 {
		select {
		case <-deadline:
			t.Fatal("preview callback was not dispatched")
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func awaitDesktopWorkspace(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for desktop.loading || desktop.workspace == nil {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-deadline:
			t.Fatal("timed out waiting for workspace load")
		}
	}
}

func waitDesktopPreview(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, kind previewViewKind) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for desktop.previewStatus.Kind != kind {
		select {
		case update := <-dispatcher.updates:
			update()
			tester.Frame()
		case <-deadline:
			t.Fatalf("timed out waiting for preview state %d; current state=%+v", kind, desktop.previewStatus)
		}
	}
	tester.Frame()
}
