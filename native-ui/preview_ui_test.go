package nativeui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestDesktopPreviewTypedOutcomesAndUnsupportedPlatform(t *testing.T) {
	path, asset, _ := seedCachedPreviewRepository(t, "typed preview outcomes")
	d, dispatcher, tester := openPreviewWindowMedia(t, path)
	d.lightboxPreview = newDesktopPreviewWithPresentation(d, d.applyLightboxPreviewOnUI, false)
	var unsupported atomic.Bool
	var outcome atomic.Uint32
	d.lightboxPreview.platformState = func() (previewViewKind, bool) {
		if unsupported.Load() {
			return previewPlatformState("darwin")
		}
		return previewViewLoading, true
	}
	d.lightboxPreview.openSession = func(string) (desktopPreviewSession, error) { return newFakePreviewSession(nil), nil }
	d.lightboxPreview.lookup = func(_ context.Context, _ desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		result := service.PreviewOutcome(outcome.Load())
		err := errors.New("synthetic preview diagnostic")
		if result == service.PreviewMiss {
			err = os.ErrNotExist
		}
		return service.PreviewResult{
			ImageID: request.ImageID, Tier: request.Tier, IsVideo: request.IsVideo,
			RequestID: request.RequestID, Version: request.Version,
			Outcome: result,
		}, err
	}
	for _, tc := range []struct {
		outcome        service.PreviewOutcome
		status, reason string
		unsupported    bool
	}{
		{outcome: service.PreviewBusy, status: "Preview is busy. Close and reopen to retry.",
			reason: "Loom could not finish reading the original. Close and reopen to retry."},
		{outcome: service.PreviewFailed, status: "The preview could not be read.",
			reason: "The original could not be read. Check the file and reopen it."},
		{outcome: service.PreviewMiss, status: "No preview is available.",
			reason: "Check that the original file is still available, then reopen it."},
		{unsupported: true, status: "Cached previews are unavailable on this platform.",
			reason: "Full-size viewing is unavailable on this platform."},
	} {
		outcome.Store(uint32(tc.outcome))
		unsupported.Store(tc.unsupported)
		openFolderPreviewForID(t, d, dispatcher, tester, asset.ID)
		awaitRepositoryPhase(t, dispatcher, func() bool {
			return d.lightbox.status == "Loading preview…"
		}, tester.Frame, "typed Lightbox result")
		s := d.lightbox
		alert, shown := tester.AccessByRole(ui.RoleAlert, lightboxOpenErrorTitle)
		if s.bitmap != nil || s.status != tc.status || !tester.HasText("Preview unavailable") ||
			!shown || alert.Description != tc.reason {
			t.Fatalf("typed Lightbox result %v: status=%q, alert=%+v, texts=%q", tc.outcome, s.status, alert, tester.Texts())
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if d.lightbox != s || s.originalNotice != "" || !tester.HasText("Preview unavailable") {
			t.Fatal("Escape did not dismiss only the alert and retain the unavailable state")
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if d.lightbox != nil {
			t.Fatal("Escape without an alert did not close Preview")
		}
	}
}

func TestDesktopPreviewUnsupportedDoesNotOpenSession(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "unsupported preview")
	var opened atomic.Int32
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, []service.LibraryRow{{
		ID: asset.ID, FileName: filepath.Base(asset.FilePath), FilePath: asset.FilePath,
	}}, func(p *desktopPreview) {
		p.platformState = func() (previewViewKind, bool) { return previewPlatformState("darwin") }
		p.openSession = func(string) (desktopPreviewSession, error) {
			opened.Add(1)
			return nil, errors.New("unexpected session open")
		}
	})
	clickAssetListItem(t, tester, desktop, asset.ID, filepath.Base(asset.FilePath))
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewUnsupported)
	if opened.Load() != 0 || !tester.HasText("Previews are unavailable on this platform.") {
		t.Fatalf("unsupported preview: opens=%d texts=%q", opened.Load(), tester.Texts())
	}
}

func TestPreviewBitmapIsReusedAndLetterboxed(t *testing.T) {
	repoPath, asset, _ := seedCachedPreviewRepository(t, "fixed preview bitmap")
	desktop, _, _ := newPreviewPaneHarness(t, repoPath, nil)
	desktop.selectedID = asset.ID
	desktop.preview.setSelection(asset.ID, false, true)()
	identity, _, _, _ := desktop.preview.current()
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
	desktop.applyPreview(identity, service.PreviewResult{Image: first}, nil, previewViewReady)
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
	desktop.applyPreview(identity, service.PreviewResult{Image: second}, nil, previewViewReady)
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

func TestApplyPreviewNilImageReleasesCommitLocks(t *testing.T) {
	const helperEnv = "LOOM_PREVIEW_NIL_IMAGE_LOCK_HELPER"
	const repoEnv = "LOOM_PREVIEW_NIL_IMAGE_LOCK_REPO"
	const configEnv = "LOOM_PREVIEW_NIL_IMAGE_LOCK_CONFIG"
	if os.Getenv(helperEnv) == "1" {
		configDir := os.Getenv(configEnv)
		t.Setenv("XDG_CONFIG_HOME", configDir)
		t.Setenv("APPDATA", configDir)
		t.Setenv("HOME", configDir)
		testApplyPreviewNilImageReleasesCommitLocks(t, os.Getenv(repoEnv))
		return
	}

	parentTemp := t.TempDir()
	repoPath := filepath.Join(parentTemp, "nil-image-repo")
	configDir := filepath.Join(parentTemp, "config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestApplyPreviewNilImageReleasesCommitLocks$")
	command.Env = append(os.Environ(), helperEnv+"=1", repoEnv+"="+repoPath, configEnv+"="+configDir)
	command.Stdout = os.Stderr
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- command.Wait() }()
	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("nil-image lock helper failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		if err := command.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("terminate hung nil-image lock helper: %v", err)
		}
		<-waited // reap before parent-owned temporary files are removed
		t.Fatal("nil-image preview commit blocked; terminated the test-owned subprocess")
	}
}

func testApplyPreviewNilImageReleasesCommitLocks(t *testing.T, repoPath string) {
	_, asset, _ := seedCachedPreviewRepositoryAt(t, repoPath)
	desktop, _, _ := newPreviewPaneHarness(t, repoPath, nil)
	desktop.selectedID = asset.ID
	desktop.preview.setSelection(asset.ID, false, true)()
	identity, _, _, _ := desktop.preview.current()

	desktop.applyPreview(identity, service.PreviewResult{}, nil, previewViewReady)
	desktop.applyPreview(identity, service.PreviewResult{}, nil, previewViewMiss)
	if desktop.previewStatus.Kind != previewViewMiss {
		t.Fatalf("second preview application did not commit after nil image: %#v", desktop.previewStatus)
	}
}

func TestDesktopPreviewCoalescesRapidSelectionAndRejectsStaleCallback(t *testing.T) {
	repoPath, _, _ := seedCachedPreviewRepository(t, "rapid preview selection")
	assets := []service.LibraryRow{
		{ID: 101, FileName: "one.png", FilePath: "one.png"},
		{ID: 202, FileName: "two.png", FilePath: "two.png"},
		{ID: 303, FileName: "three.png", FilePath: "three.png"},
	}
	desktop, tester, dispatcher := newPreviewPaneHarness(t, repoPath, assets, isolateForegroundPreviewDiagnostics)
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
	clickAssetListItem(t, tester, desktop, 101, "one.png")
	if got := awaitPreviewStart(t, started); got != 101 {
		t.Fatalf("first request image = %d", got)
	}
	clickAssetListItem(t, tester, desktop, 202, "two.png")
	clickAssetListItem(t, tester, desktop, 303, "three.png")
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
	clickAssetListItem(t, tester, desktop, 202, "two.png")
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
	desktop, dispatcher, tester := openPreviewWindowMedia(t, repoPath)
	desktop.lightboxPreview = newDesktopPreviewWithPresentation(desktop, desktop.applyLightboxPreviewOnUI, false)
	preview := desktop.lightboxPreview
	preview.platformState = func() (previewViewKind, bool) { return previewViewLoading, true }
	preview.openSession = func(string) (desktopPreviewSession, error) { return newFakePreviewSession(nil), nil }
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
	preview.lookup = func(_ context.Context, _ desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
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
	openFolderPreviewForID(t, desktop, dispatcher, tester, asset.ID)
	if got := awaitPreviewCall(t, started); got != 1 {
		t.Fatalf("first preview call = %d", got)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	// Keep the internal same-window Back drain contract without adding a
	// Recent button to the Wails shell. Hosted window Close is tested separately.
	desktop.backToRecent()
	if desktop.workspace == nil || !desktop.loading {
		t.Fatalf("Back did not retain the current workspace while navigation was pending: workspace=%#v loading=%t", desktop.workspace, desktop.loading)
	}
	desktop.stateMu.Lock()
	commandID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, commandID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != nil {
		t.Fatalf("successful Back kept the workspace open: %#v", desktop.workspace)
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
	openFolderPreviewForID(t, desktop, dispatcher, tester, secondAsset.ID)
	releaseOld()
	if got := awaitPreviewCall(t, started); got != 2 {
		t.Fatalf("second-repository preview call = %d", got)
	}
	awaitRepositoryPhase(t, dispatcher, func() bool {
		return desktop.lightbox.status == "Loading preview…"
	}, tester.Frame, "second repository preview")
	s := desktop.lightbox
	alert, shown := tester.AccessByRole(ui.RoleAlert, lightboxOpenErrorTitle)
	if desktop.workspace.Repository.Path != secondRepo.Path || s.status != "No preview is available." || s.bitmap != nil ||
		!shown || alert.Description != "Check that the original file is still available, then reopen it." {
		t.Fatal("late first-repository completion replaced the second repository state")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.lightbox != s || s.originalNotice != "" {
		t.Fatal("Escape must dismiss the notice before closing Preview")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.lightbox != nil {
		t.Fatal("Escape without an alert did not close Preview")
	}
	openFolderPreviewForID(t, desktop, dispatcher, tester, secondAsset.ID)
	if got := awaitPreviewCall(t, started); got != 3 {
		t.Fatalf("third preview call = %d", got)
	}
	desktop.Close()
	select {
	case <-preview.done:
		t.Fatal("close blocked/did not wait for delayed lookup before release")
	default:
	}
	releaseWindowClose()
	select {
	case <-preview.done:
	case <-time.After(2 * time.Second):
		t.Fatal("preview session did not drain after close")
	}
	var summary previewShutdownError
	if err := preview.wait(context.Background()); !errors.As(err, &summary) || summary.diagnostics.cleanupFailures != 1 {
		t.Fatalf("close-time cleanup diagnostic = %v, want one bounded cleanup failure", err)
	}
}

// The synthetic primary-preview lookup owns these diagnostic assertions.
// Background Grid requests have no source file or failure in this fixture.
func isolateForegroundPreviewDiagnostics(p *desktopPreview) {
	p.canvasPosterLookup = func(context.Context, desktopPreviewSession, service.PreviewRequest) (service.PreviewResult, error) {
		return service.PreviewResult{Outcome: service.PreviewMiss}, nil
	}
}

func newPreviewPaneHarness(t *testing.T, repoPath string, assets []service.LibraryRow, configure ...func(*desktopPreview)) (*Desktop, *ui.Tester, *queuedDispatcher) {
	t.Helper()
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{Path: repoPath}, Assets: assets, Canvas: &service.CanvasData{}, Viewport: service.Viewport{Zoom: 1}}
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	desktop.preview.platformState = func() (previewViewKind, bool) { return previewViewLoading, true }
	desktop.preview.openSession = func(string) (desktopPreviewSession, error) { return newFakePreviewSession(nil), nil }
	for _, setup := range configure {
		setup(desktop.preview)
	}
	desktop.preview.setRepository(repoPath)()
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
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
