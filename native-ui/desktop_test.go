package nativeui

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

type queuedDispatcher struct {
	updates chan func()
}

func newQueuedDispatcher() *queuedDispatcher {
	return &queuedDispatcher{updates: make(chan func(), 16)}
}

func (d *queuedDispatcher) Invalidate()            {}
func (d *queuedDispatcher) Dispatch(update func()) { d.updates <- update }

func TestBackInvalidatesDelayedWorkspaceLoad(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)

	started := make(chan struct{})
	release := make(chan struct{})
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(started)
		<-release // Deliberately ignores cancellation to exercise stale-result guards.
		return workspaceFixture("stale"), nil, nil
	})
	<-started
	desktop.backToRecent()
	close(release)
	update := awaitUpdate(t, dispatcher)
	update()
	if desktop.workspace != nil || desktop.loading || desktop.errorText != "" {
		t.Fatalf("Back accepted stale completion: workspace=%#v loading=%v error=%q", desktop.workspace, desktop.loading, desktop.errorText)
	}
}

func TestRepositorySwitchPublishesOnlyLatestLoad(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(firstStarted)
		<-releaseFirst
		return workspaceFixture("first"), nil, nil
	})
	<-firstStarted
	secondStarted := make(chan struct{})
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(secondStarted)
		return workspaceFixture("second"), nil, nil
	})
	close(releaseFirst)
	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("latest repository load did not start")
	}
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace == nil || desktop.workspace.Repository.Path != "second" || desktop.loading {
		t.Fatalf("switch result = %#v, loading=%v", desktop.workspace, desktop.loading)
	}
}

func TestQueuedOldCompletionCannotClearNewOperationState(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		return workspaceFixture("old"), nil, nil
	})
	oldCompletion := awaitUpdate(t, dispatcher)

	newStarted, releaseNew := make(chan struct{}), make(chan struct{})
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(newStarted)
		<-releaseNew
		return nil, nil, context.DeadlineExceeded
	})
	<-newStarted
	desktop.errorText = "new operation error"
	oldCompletion()
	if !desktop.loading || desktop.errorText != "new operation error" || desktop.workspace != nil {
		t.Fatalf("stale completion changed newer state: loading=%v error=%q workspace=%#v", desktop.loading, desktop.errorText, desktop.workspace)
	}
	close(releaseNew)
	awaitUpdate(t, dispatcher)()
	if desktop.loading || desktop.errorText == "" {
		t.Fatalf("new completion state: loading=%v error=%q", desktop.loading, desktop.errorText)
	}
}

func TestClosePreventsDelayedLoadsFromDispatching(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(started)
		<-release
		close(finished)
		return workspaceFixture("after-close"), nil, nil
	})
	<-started
	desktop.Close()
	close(release)
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("load did not finish")
	}
	select {
	case update := <-dispatcher.updates:
		update()
		t.Fatal("closed desktop received a state update")
	default:
	}
	if desktop.workspace != nil {
		t.Fatalf("closed desktop restored workspace: %#v", desktop.workspace)
	}
}

func TestCameraSaveCoalescesToLastIntentWithoutReloadingWorkspace(t *testing.T) {
	isolateConfigDir(t)
	desktop := NewDesktop(nil)
	desktop.workspace = workspaceFixture("camera")
	originalWorkspace := desktop.workspace
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	savedSignal := make(chan service.Viewport, 3)
	var mu sync.Mutex
	var saved []service.Viewport
	desktop.setViewport = func(_ string, viewport service.Viewport) error {
		mu.Lock()
		saved = append(saved, viewport)
		index := len(saved)
		mu.Unlock()
		savedSignal <- viewport
		if index == 1 {
			close(firstStarted)
			<-releaseFirst
			return errors.New("obsolete camera write failed")
		}
		return nil
	}
	desktop.attachDispatcher(newQueuedDispatcher())
	desktop.changeCamera(service.Viewport{X: 10, Zoom: 1.1})
	<-firstStarted
	desktop.changeCamera(service.Viewport{X: 20, Zoom: 1.2})
	desktop.changeCamera(service.Viewport{X: 30, Zoom: 1.3})
	close(releaseFirst)
	for range 2 {
		select {
		case <-savedSignal:
		case <-time.After(2 * time.Second):
			t.Fatal("last camera intent was not saved")
		}
	}
	mu.Lock()
	got := append([]service.Viewport(nil), saved...)
	mu.Unlock()
	if len(got) != 2 || got[0].X != 10 || got[1].X != 30 || got[1].Zoom != 1.3 {
		t.Fatalf("saved camera intents = %#v; want first and latest only", got)
	}
	if desktop.workspace != originalWorkspace {
		t.Fatal("camera change reloaded the workspace")
	}
	if desktop.workspace.Viewport.X != 30 || desktop.workspace.Viewport.Zoom != 1.3 {
		t.Fatalf("workspace camera = %#v", desktop.workspace.Viewport)
	}
	select {
	case update := <-desktop.dispatcher.(*queuedDispatcher).updates:
		update()
	default:
	}
	if desktop.cameraErrors["camera"] != "" {
		t.Fatalf("stale camera error survived newer success: %q", desktop.cameraErrors["camera"])
	}
}

func TestBackDrainsQueuedCameraIntentBeforeLeavingRepository(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "camera-back")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := repoapp.New(nil).Open(repoPath); err != nil {
		t.Fatal(err)
	}
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	desktop.workspace = workspaceFixture(repoPath)
	firstStarted, releaseFirst := make(chan struct{}), make(chan struct{})
	saved := make(chan service.Viewport, 2)
	var count int
	desktop.setViewport = func(_ string, viewport service.Viewport) error {
		count++
		saved <- viewport
		if count == 1 {
			close(firstStarted)
			<-releaseFirst
		}
		return nil
	}
	desktop.changeCamera(service.Viewport{X: 10, Zoom: 1.1})
	<-firstStarted
	desktop.changeCamera(service.Viewport{X: 42, Zoom: 1.4})
	desktop.backToRecent()
	close(releaseFirst)
	gotFirst, gotLatest := <-saved, <-saved
	if gotFirst.X != 10 || gotLatest.X != 42 || gotLatest.Zoom != 1.4 {
		t.Fatalf("camera writes before Back = %#v then %#v", gotFirst, gotLatest)
	}
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != nil || desktop.loading {
		t.Fatalf("Back state after camera drain = workspace %#v, loading %v", desktop.workspace, desktop.loading)
	}
}

func TestBackDuringPlacementCommitReconcilesPersistedResult(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "placement-back")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "asset.png"), color.RGBA{R: 90, G: 120, B: 180, A: 255})
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ScanAndRegisterImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("registered images = %#v, %v", images, err)
	}
	imageID := images[0].ID
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	repository, err := repoapp.New(nil).Open(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := LoadWorkspace(*repository)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	desktop.workspace = workspace
	desktop.canvasBounds = canvasBounds{width: 600, height: 400}
	enteredCommit, releaseCommit := make(chan struct{}), make(chan struct{})
	desktop.placeImages = func(path string, ids []int64, x, y float64) error {
		close(enteredCommit)
		<-releaseCommit
		return (&service.ImageService{}).PlaceImages(path, ids, x, y)
	}
	desktop.placeAsset(imageID)
	select {
	case <-enteredCommit:
	case <-time.After(2 * time.Second):
		t.Fatal("placement did not reach its commit boundary")
	}
	desktop.backToRecent()
	close(releaseCommit)
	deadline := time.After(2 * time.Second)
	for desktop.loading || !strings.Contains(desktop.noticeText, "committed") {
		select {
		case update := <-dispatcher.updates:
			update()
		case <-deadline:
			t.Fatalf("placement completion was not reconciled after Back: loading=%v notice=%q", desktop.loading, desktop.noticeText)
		}
	}
	if desktop.workspace != nil {
		t.Fatalf("Back restored workspace after placement commit: %#v", desktop.workspace)
	}
	refreshed, err := LoadWorkspace(*repository)
	if err != nil || !imageIsPlaced(refreshed, imageID) {
		t.Fatalf("persisted placement for image %d = %v, load error = %v", imageID, imageIsPlaced(refreshed, imageID), err)
	}
}

func awaitUpdate(t *testing.T, dispatcher *queuedDispatcher) func() {
	t.Helper()
	select {
	case update := <-dispatcher.updates:
		return update
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for UI dispatch")
		return nil
	}
}

func workspaceFixture(path string) *WorkspaceData {
	return &WorkspaceData{Repository: repoapp.Repository{Path: filepath.Clean(path)}, Canvas: &service.CanvasData{}, Viewport: service.Viewport{Zoom: 1}}
}
