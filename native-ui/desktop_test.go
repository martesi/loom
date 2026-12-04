package nativeui

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"loom/internal/repoapp"
	"loom/internal/service"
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
	awaitUpdate(t, dispatcher)()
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
