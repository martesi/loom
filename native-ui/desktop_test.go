package nativeui

import (
	"context"
	"path/filepath"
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
