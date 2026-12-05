package nativeui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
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
	label := filepath.Base(repoPath)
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
	if runtime.GOOS != "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewUnsupported)
		if !tester.HasText("Cached previews are unavailable on this platform.") {
			t.Fatal("unsupported preview message missing")
		}
		return
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	shot := tester.Image()
	if !hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(shot) {
		writeScreenshot(t, "workspace-cached-preview-missing-pixels", shot)
		t.Fatal("Assets detail pane did not render pixels from the preseeded cached WebP")
	}
	assertPreviewScreenshotRejectsShiftAndScale(t, shot)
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

func TestDesktopAssetsShowsPreseededCachedVideoWebP(t *testing.T) {
	repoPath, asset, cachePath := seedCachedVideoRepository(t, "cached video preview")
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	label := filepath.Base(repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open video repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("preseeded video WebP missing: %v", err)
	}
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatalf("select video asset: %v; texts=%q", err, tester.Texts())
	}
	if runtime.GOOS != "linux" {
		waitDesktopPreview(t, desktop, dispatcher, tester, previewViewUnsupported)
		if !tester.HasText("Cached previews are unavailable on this platform.") {
			t.Fatal("unsupported preview message missing")
		}
		return
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	identity, _, _, _ := desktop.preview.current()
	if !identity.isVideo || identity.tier != 320 || previewTierForMedia(identity.isVideo) != 320 {
		t.Fatalf("video preview identity = video:%t tier:%d", identity.isVideo, identity.tier)
	}
	shot := tester.Image()
	if !hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(shot) {
		t.Fatal("video Assets detail pane did not render the preseeded 320px WebP cache")
	}
	assertPreviewScreenshotRejectsShiftAndScale(t, shot)
	writeScreenshot(t, "workspace-cached-video-preview", shot)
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
	label := filepath.Base(repoPath)
	if err := tester.Click(label); err != nil {
		t.Fatalf("open recent repository: %v", err)
	}
	awaitDesktopWorkspace(t, desktop, dispatcher)
	tester.Frame()
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatal(err)
	}
	want, message := previewViewMiss, "No cached preview is available. This view does not generate previews."
	if runtime.GOOS != "linux" {
		want, message = previewViewUnsupported, "Cached previews are unavailable on this platform."
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, want)
	if !tester.HasText(message) {
		t.Fatalf("cache miss state missing: %q", tester.Texts())
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("cache miss path was generated or replaced: %v", err)
	}
}

func TestCanvasSelectionFilteredOnAssetsEntryCancelsLateRealPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	repoPath, cachedAsset, _ := seedCachedPreviewRepository(t, "canvas pairing preview cancellation")
	writePNG(t, filepath.Join(repoPath, "unpaired.png"), color.RGBA{R: 40, G: 180, B: 90, A: 255})
	writePNG(t, filepath.Join(repoPath, "trashed.png"), color.RGBA{R: 180, G: 90, B: 40, A: 255})
	repository, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	var unpairedID, trashedID int64
	for _, item := range images {
		switch filepath.Base(item.FilePath) {
		case "unpaired.png":
			unpairedID = item.ID
		case "trashed.png":
			trashedID = item.ID
		}
		if item.ID == cachedAsset.ID || item.ID == unpairedID {
			x := 20.0
			if item.ID == unpairedID {
				x = 300
			}
			if _, err := repository.DB.Exec(`UPDATE images SET canvas_x = ?, canvas_y = 20 WHERE id = ?`, x, item.ID); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
	}
	if unpairedID == 0 || trashedID == 0 {
		_ = repository.Close()
		t.Fatalf("fixture IDs missing: unpaired=%d trashed=%d", unpairedID, trashedID)
	}
	if _, err := repository.DB.Exec(`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (?, ?)`, cachedAsset.ID, trashedID); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if err := (&service.ImageService{}).TrashImage(repoPath, trashedID); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := LoadWorkspace(*opened)
	if err != nil {
		t.Fatal(err)
	}
	var pairedRow, unpairedRow *service.LibraryRow
	for i := range workspace.Assets {
		row := &workspace.Assets[i]
		if row.ID == cachedAsset.ID {
			pairedRow = row
		}
		if row.ID == unpairedID {
			unpairedRow = row
		}
	}
	if pairedRow == nil || !pairedRow.Paired || unpairedRow == nil || unpairedRow.Paired {
		t.Fatalf("loaded rows do not preserve trashed-endpoint pairing: %#v", workspace.Assets)
	}
	if len(workspace.Canvas.Images) == 0 {
		t.Fatal("Canvas has no loaded image rows")
	}

	desktop := NewDesktop(nil)
	desktop.workspace = workspace
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.setRepository(repoPath)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	var lookedUp struct {
		result service.PreviewResult
		err    error
	}
	lookupDone := make(chan struct{})
	requestCanceled := make(chan struct{})
	releaseLookup := make(chan struct{})
	var lookupDoneOnce, canceledOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseLookup) }) }
	t.Cleanup(release)
	var calls atomic.Int32
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		calls.Add(1)
		result, err := session.Lookup(ctx, request)
		lookedUp.result, lookedUp.err = result, err
		lookupDoneOnce.Do(func() { close(lookupDone) })
		select {
		case <-ctx.Done():
			canceledOnce.Do(func() { close(requestCanceled) })
			<-releaseLookup
		case <-releaseLookup:
		}
		return result, err
	}
	assetLabel := fmt.Sprintf("%s · %d", pairedRow.FileName, pairedRow.ID)
	if err := tester.Click(assetLabel); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lookupDone:
	case <-time.After(3 * time.Second):
		t.Fatal("real cached preview lookup did not complete")
	}
	if lookedUp.err != nil || lookedUp.result.Outcome != service.PreviewReady || lookedUp.result.Image == nil {
		t.Fatalf("real cached preview result = outcome %v, image=%t, err=%v", lookedUp.result.Outcome, lookedUp.result.Image != nil, lookedUp.err)
	}
	filterAction := desktop.pairingFilterAction()
	filterAction(pairingPaired)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-requestCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("leaving Assets did not cancel its active preview request")
	}
	unpairedLabel := fmt.Sprintf("%s · %d", unpairedRow.FileName, unpairedRow.ID)
	if err := tester.Click(unpairedLabel); err != nil {
		t.Fatalf("select unpaired row on Canvas: %v; text=%q", err, tester.Texts())
	}
	if desktop.selectedID != unpairedID {
		t.Fatalf("Canvas selection = %d, want unpaired asset %d", desktop.selectedID, unpairedID)
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("filtered Canvas selection survived Assets entry: selected=%d preview=%+v", desktop.selectedID, desktop.previewStatus)
	}
	if desktop.previewPixels == nil || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatal("Assets entry did not leave the preview bitmap cleared")
	}
	_, _, requested, closed := desktop.preview.current()
	if requested || closed || calls.Load() != 1 {
		t.Fatalf("filtered unpaired selection queued an Assets preview: requested=%v closed=%v calls=%d", requested, closed, calls.Load())
	}
	release()
	desktop.Close()
	if err := desktop.preview.wait(context.Background()); err != nil {
		t.Fatalf("drain real preview session: %v", err)
	}
	if calls.Load() != 1 || desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle || desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("late preview changed filtered Assets state: calls=%d selected=%d status=%+v pixel=%v", calls.Load(), desktop.selectedID, desktop.previewStatus, desktop.previewPixels.RGBAAt(0, 0))
	}
}

func TestDesktopPreviewTypedOutcomesAndUnsupportedPlatform(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "typed preview outcomes")
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, []service.LibraryRow{{
		ID: asset.ID, FileName: filepath.Base(asset.FilePath), FilePath: asset.FilePath,
	}})
	var calls atomic.Int32
	outcomes := []service.PreviewOutcome{service.PreviewBusy, service.PreviewFailed, service.PreviewMiss}
	desktop.preview.lookup = func(_ context.Context, _ desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		index := int(calls.Add(1) - 1)
		outcome := outcomes[min(index, len(outcomes)-1)]
		return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: outcome}, errors.New("synthetic preview diagnostic")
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
	desktop.applyPreview(previewIdentity{repository: repoPath, imageID: asset.ID, tier: previewTier}, service.PreviewResult{}, nil, previewViewUnsupported)
	tester.Frame()
	if !tester.HasText("Cached previews are unavailable on this platform.") {
		t.Fatalf("unsupported-platform message missing: %q", tester.Texts())
	}
}

func TestDesktopPreviewUnsupportedDoesNotOpenSession(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "unsupported preview")
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, []service.LibraryRow{{
		ID: asset.ID, FileName: filepath.Base(asset.FilePath), FilePath: asset.FilePath,
	}})
	desktop.preview.platformState = func() (previewViewKind, bool) { return previewPlatformState("windows") }
	var opened atomic.Int32
	desktop.preview.openSession = func(string) (desktopPreviewSession, error) {
		opened.Add(1)
		return nil, errors.New("unexpected session open")
	}
	if err := tester.Click(fmt.Sprintf("%s · %d", filepath.Base(asset.FilePath), asset.ID)); err != nil {
		t.Fatal(err)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewUnsupported)
	if opened.Load() != 0 || !tester.HasText("Cached previews are unavailable on this platform.") {
		t.Fatalf("unsupported preview: opens=%d texts=%q", opened.Load(), tester.Texts())
	}
}

func TestPreviewBitmapIsReusedAndLetterboxed(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "fixed preview bitmap")
	desktop, _, _ := newPreviewPaneHarness(t, repoPath, nil)
	desktop.selectedID = asset.ID
	desktop.ensurePreviewBitmap()
	bitmap, buffer := desktop.previewBitmap, desktop.previewPixels
	first := image.NewRGBA(image.Rect(0, 0, 20, 10))
	for y := 0; y < first.Bounds().Dy(); y++ {
		for x := 0; x < first.Bounds().Dx(); x++ {
			first.SetRGBA(x, y, color.RGBA{R: 220, G: 30, B: 45, A: 255})
		}
	}
	for y := 0; y < first.Bounds().Dy(); y++ {
		for x := 0; x < 4; x++ {
			first.SetRGBA(x, y, color.RGBA{})
		}
	}
	desktop.applyPreview(previewIdentity{repository: repoPath, imageID: asset.ID, tier: previewTier}, service.PreviewResult{Image: first}, nil, previewViewReady)
	if got := buffer.RGBAAt(10, 10); got.A != 0 {
		t.Fatalf("wide image did not keep top letterbox clear: %v", got)
	}
	if got := buffer.RGBAAt(0, previewBitmapSide/2); got.A != 0 {
		t.Fatalf("source transparency was not preserved at left content edge: %v", got)
	}
	if got := buffer.RGBAAt(100, previewBitmapSide/2); got.R < 200 || got.G > 60 || got.B > 70 || got.A != 255 {
		t.Fatalf("wide image opaque content pixel = %v", got)
	}
	if got := buffer.RGBAAt(previewBitmapSide-1, previewBitmapSide/2); got.R < 200 || got.G > 60 || got.B > 70 || got.A != 255 {
		t.Fatalf("wide image right content edge = %v", got)
	}
	second := image.NewRGBA(image.Rect(0, 0, 10, 20))
	for i := 0; i < len(second.Pix); i += 4 {
		second.Pix[i], second.Pix[i+1], second.Pix[i+2], second.Pix[i+3] = 20, 190, 55, 255
	}
	desktop.applyPreview(previewIdentity{repository: repoPath, imageID: asset.ID, tier: previewTier}, service.PreviewResult{Image: second}, nil, previewViewReady)
	if desktop.previewBitmap != bitmap || desktop.previewPixels != buffer {
		t.Fatal("preview replaced its per-window bitmap or RGBA buffer")
	}
	if w, h := bitmap.Size(); w != previewBitmapSide || h != previewBitmapSide || len(buffer.Pix) != previewBitmapSide*previewBitmapSide*4 {
		t.Fatalf("preview storage changed: %dx%d, %d bytes", w, h, len(buffer.Pix))
	}
	if got := buffer.RGBAAt(10, previewBitmapSide/2); got.A != 0 {
		t.Fatalf("tall image did not keep left letterbox clear: %v", got)
	}
	if got := buffer.RGBAAt(previewBitmapSide/2, 10); got.G < 160 || got.R > 60 || got.B > 80 || got.A != 255 {
		t.Fatalf("tall image top content edge = %v", got)
	}
	if got := buffer.RGBAAt(previewBitmapSide/2, previewBitmapSide-1); got.G < 160 || got.R > 60 || got.B > 80 || got.A != 255 {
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
	delayedCleanupErr := errors.New("delayed preview cleanup failure")
	queuedCleanupErr := errors.New("queued preview cleanup failure")
	desktop.preview.lookup = func(_ context.Context, _ desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
		}
		calls.Add(1)
		started <- request.ImageID
		if request.ImageID == 101 {
			<-release // model cleanup failing after the request was superseded
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewFailed, CleanupFailed: true}, errors.Join(os.ErrNotExist, delayedCleanupErr)
		}
		if request.ImageID == 303 {
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewFailed, CleanupFailed: true}, errors.Join(os.ErrNotExist, queuedCleanupErr)
		}
		return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewMiss}, os.ErrNotExist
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
	if desktop.previewStatus.Kind != previewViewLoading {
		t.Fatalf("rejected callback changed UI state: %+v", desktop.previewStatus)
	}
	if got := awaitPreviewStart(t, started); got != 202 {
		t.Fatalf("latest request image = %d, want 202", got)
	}
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewMiss)
	if calls.Load() != 3 || maximum.Load() != 1 || len(dispatcher.updates) > 1 {
		t.Fatalf("preview bounds: calls=%d max-active=%d pending=%d", calls.Load(), maximum.Load(), len(dispatcher.updates))
	}
	desktop.Close()
	var summary previewShutdownError
	if err := desktop.preview.wait(context.Background()); !errors.As(err, &summary) || summary.diagnostics.totalFailures != 2 || summary.diagnostics.cleanupFailures != 2 {
		t.Fatalf("shutdown diagnostics = %v; want bounded summary for both stale and rejected callback failures", err)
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
	closeCleanupErr := errors.New("close-time preview cleanup failure")
	desktop.preview.lookup = func(_ context.Context, _ desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		call := calls.Add(1)
		started <- call
		switch call {
		case 1:
			<-releaseBack // completes late after Back and a repository switch
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewReady, Image: image.NewUniform(color.RGBA{R: 240, A: 255})}, nil
		case 2:
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewMiss}, os.ErrNotExist
		default:
			<-releaseClose // completion is delayed while the window closes
			return service.PreviewResult{ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo, RequestID: request.RequestID, Version: request.Version, Outcome: service.PreviewFailed, CleanupFailed: true}, closeCleanupErr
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
	secondLabel := secondRepo.Name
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
	var summary previewShutdownError
	if err := desktop.preview.wait(context.Background()); !errors.As(err, &summary) || summary.diagnostics.cleanupFailures != 1 {
		t.Fatalf("close-time cleanup diagnostic = %v, want one bounded cleanup failure", err)
	}
}

func newPreviewPaneHarness(t *testing.T, repoPath string, assets []service.LibraryRow) (*Desktop, *ui.Tester, *queuedDispatcher) {
	t.Helper()
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: repoPath}, Assets: assets, Canvas: &service.CanvasData{}, Viewport: service.Viewport{Zoom: 1}}
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.platformState = func() (previewViewKind, bool) { return previewViewLoading, true }
	desktop.preview.openSession = func(string) (desktopPreviewSession, error) { return newFakePreviewSession(nil), nil }
	desktop.preview.setRepository(repoPath)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1200, 800)
	tester.Frame()
	return desktop, tester, dispatcher
}

type fakePreviewSession struct {
	once     sync.Once
	done     chan struct{}
	closeErr error
}

func newFakePreviewSession(err error) *fakePreviewSession {
	return &fakePreviewSession{done: make(chan struct{}), closeErr: err}
}
func (s *fakePreviewSession) Close() <-chan struct{} {
	s.once.Do(func() { close(s.done) })
	return s.done
}
func (s *fakePreviewSession) CloseError() error { <-s.Close(); return s.closeErr }
func (s *fakePreviewSession) Lookup(context.Context, service.PreviewRequest) (service.PreviewResult, error) {
	return service.PreviewResult{}, errors.New("fake lookup not configured")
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
