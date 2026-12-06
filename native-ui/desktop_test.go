package nativeui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type queuedDispatcher struct {
	updates    chan func()
	wrapUpdate func(func()) func()
}

func newQueuedDispatcher() *queuedDispatcher {
	return &queuedDispatcher{updates: make(chan func(), 16)}
}

func (d *queuedDispatcher) Invalidate() {}
func (d *queuedDispatcher) Dispatch(update func()) {
	if d.wrapUpdate != nil {
		update = d.wrapUpdate(update)
	}
	d.updates <- update
}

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
	desktop.stateMu.Lock()
	oldID := desktop.activeID
	desktop.stateMu.Unlock()
	if oldID == 0 {
		t.Fatal("initial workspace load did not start")
	}
	close(release)
	awaitCommand(t, desktop.owner, oldID)
	queuedUpdate := awaitUpdate(t, dispatcher)

	desktop.backToRecent()
	desktop.stateMu.Lock()
	backID := desktop.activeID
	desktop.stateMu.Unlock()
	if backID == 0 {
		t.Fatal("Back did not start its recent-list refresh")
	}
	awaitCommand(t, desktop.owner, backID)
	queuedUpdate()
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != nil || desktop.loading || desktop.errorText != "" {
		t.Fatalf("Back accepted stale completion: workspace=%#v loading=%v error=%q", desktop.workspace, desktop.loading, desktop.errorText)
	}
}

func TestDesktopCloseResetsCommandPalette(t *testing.T) {
	desktop := &Desktop{palette: CommandPaletteState{
		Open: true, Query: "canvas", AssetRepositoryID: "repo", AssetRequestID: "stale",
		optionsOpened: true, inputFocused: true, restoreFocus: true,
		emission: paletteEmission{
			Context: paletteEmissionContext{Query: "canvas", OwnerGeneration: 7, Ready: true},
			Options: []paletteEmittedOption{{ID: "command:stale", Enabled: true}}, PopupEmitted: true,
		},
	}}
	desktop.Close()
	palette := desktop.palette
	if palette.Open || palette.Query != "" || palette.AssetRepositoryID != "" || palette.AssetRequestID != "" ||
		palette.optionsOpened || palette.inputFocused || palette.restoreFocus ||
		palette.emission.Context != (paletteEmissionContext{}) || palette.emission.Options != nil || palette.emission.PopupEmitted {
		t.Fatalf("closed desktop retained palette state: %#v", desktop.palette)
	}
}

func TestBackIgnoresLoadThatFinishesAfterBackBegins(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	loadStarted := make(chan struct{})
	releaseLoad := make(chan struct{})
	var releaseLoadOnce sync.Once
	finishLoad := func() { releaseLoadOnce.Do(func() { close(releaseLoad) }) }
	t.Cleanup(func() {
		finishLoad()
		closeDesktopAndWait(t, desktop)
	})

	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(loadStarted)
		<-releaseLoad // Ignore cancellation so completion occurs after Back.
		return workspaceFixture("delayed stale"), nil, nil
	})
	awaitSignal(t, loadStarted, "delayed workspace load start")
	desktop.stateMu.Lock()
	oldID := desktop.activeID
	desktop.stateMu.Unlock()
	if oldID == 0 {
		t.Fatal("initial workspace load did not start")
	}
	desktop.backToRecent()
	desktop.stateMu.Lock()
	backID := desktop.activeID
	desktop.stateMu.Unlock()
	if backID == 0 || backID == oldID {
		t.Fatalf("Back active command ID = %d, old command ID = %d", backID, oldID)
	}
	finishLoad()
	awaitCommand(t, desktop.owner, oldID)
	oldWake := awaitUpdate(t, dispatcher)
	awaitCommand(t, desktop.owner, backID)
	oldWake()
	if desktop.workspace != nil || desktop.loading || desktop.errorText != "" {
		t.Fatalf("Back refresh state = workspace=%#v loading=%v error=%q; want completed recent view", desktop.workspace, desktop.loading, desktop.errorText)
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

func TestRejectedNavigationKeepsCurrentTransitionActive(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		closeDesktopAndWait(t, desktop)
	})
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand && command.generation == 1 {
			close(started)
			<-release
		}
		return execute(command)
	})
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		return workspaceFixture("accepted initial"), nil, nil
	})
	awaitSignal(t, started, "initial navigation gate")
	desktop.stateMu.Lock()
	oldID, oldGeneration := desktop.activeID, desktop.generation
	desktop.stateMu.Unlock()
	acceptedNavigation := desktop.owner.CurrentNavigationOutcome()
	if acceptedNavigation.ID != oldID || acceptedNavigation.Generation != oldGeneration ||
		acceptedNavigation.Session == "" || acceptedNavigation.Transition.kind != navigationReplace || acceptedNavigation.Terminal {
		t.Fatalf("accepted navigation identity was not installed atomically: %#v", acceptedNavigation)
	}
	fillerDone := make([]<-chan struct{}, 0, commandQueueLimit)
	for index := 0; index < commandQueueLimit; index++ {
		id, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: fmt.Sprintf("full-%d", index)})
		if !accepted {
			t.Fatalf("queue accepted only %d filler commands", index)
		}
		fillerDone = append(fillerDone, desktop.owner.completion(id))
	}
	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		return workspaceFixture("rejected replacement"), nil, nil
	})
	desktop.stateMu.Lock()
	gotID, gotGeneration := desktop.activeID, desktop.generation
	desktop.stateMu.Unlock()
	if gotID != oldID || gotGeneration != oldGeneration || !desktop.loading || desktop.workspace != nil {
		t.Fatalf("queue rejection replaced active navigation: id=%d/%d generation=%d/%d loading=%v workspace=%#v",
			gotID, oldID, gotGeneration, oldGeneration, desktop.loading, desktop.workspace)
	}
	releaseOnce.Do(func() { close(release) })
	awaitCommand(t, desktop.owner, oldID)
	for index, done := range fillerDone {
		awaitCompletion(t, done, fmt.Sprintf("queue filler %d", index))
	}
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace == nil || desktop.workspace.Repository.Path != "accepted initial" {
		t.Fatalf("preserved navigation did not publish its result: %#v", desktop.workspace)
	}
}

func TestFailedBackToRecentKeepsMountedWorkspace(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "recent-list failure repository")
	repository := seedRepositoryWithOneImage(t, repositoryPath)
	if err := os.MkdirAll(filepath.Join(configDirForTest(t), "Loom"), 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(configDirForTest(t), "Loom", "config.json")
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(repository.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	workspace := desktop.workspace
	selectedID := workspace.Assets[0].ID
	desktop.selectAsset(selectedID)
	if err := os.WriteFile(configPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop.backToRecent()
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, navigationID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != workspace || desktop.selectedID != selectedID || desktop.loading || desktop.errorText == "" {
		t.Fatalf("failed Back changed the mounted workspace: workspaceSame=%v selected=%d/%d loading=%v error=%q",
			desktop.workspace == workspace, desktop.selectedID, selectedID, desktop.loading, desktop.errorText)
	}
}

func configDirForTest(t *testing.T) string {
	t.Helper()
	if configDir, err := os.UserConfigDir(); err == nil {
		return configDir
	}
	t.Fatal("user config directory unavailable")
	return ""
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
	case <-desktop.shutdownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("command owner did not drain during window close")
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

func TestWaitForShutdownDrainsBlockedNavigationAndReportsTimeout(t *testing.T) {
	isolateConfigDir(t)
	repoPath := filepath.Join(t.TempDir(), "blocked shutdown open")
	if err := os.MkdirAll(repoPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(repoPath, "fixture.png"), color.RGBA{R: 40, G: 120, B: 200, A: 255})
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	started := make(chan struct{})
	release := make(chan struct{})
	mutated := make(chan struct{})
	openedPath := ""
	var releaseOnce sync.Once
	releaseMutation := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(func() {
		releaseMutation()
		closeDesktopAndWait(t, desktop)
	})

	desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
		close(started)
		<-release
		opened, err := repoapp.New(nil).Open(repoPath)
		if err != nil {
			return nil, nil, err
		}
		openedPath = opened.Path
		workspace, err := LoadWorkspace(*opened)
		if err != nil {
			return nil, nil, err
		}
		recent, err := repoapp.New(nil).ListRecent()
		close(mutated)
		return workspace, recent, err
	})
	<-started
	desktop.Close()

	timeout, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	err := desktop.WaitForShutdown(timeout)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may still be running") {
		t.Fatalf("timed shutdown error = %v, want explicit incomplete-work timeout", err)
	}

	releaseMutation()
	drain, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := desktop.WaitForShutdown(drain); err != nil {
		t.Fatalf("wait after blocked work was released: %v", err)
	}
	select {
	case <-mutated:
	default:
		t.Fatal("shutdown returned before the accepted operation finished")
	}
	if openedPath == "" || !hasRecentRepository(t, openedPath) {
		t.Fatalf("blocked repository open did not finish its recent-list mutation: %q", openedPath)
	}
	assets, err := (&service.LibraryService{}).ListImages(openedPath, service.LibraryQuery{Status: "active"})
	if err != nil || len(assets) != 1 || assets[0].Width != 32 || assets[0].Height != 24 {
		t.Fatalf("blocked workspace scan did not finish its image registration: %#v, %v", assets, err)
	}
}

func TestWaitForShutdownReportsTerminalBarrierFailures(t *testing.T) {
	for _, test := range []struct {
		name   string
		status commandStatus
	}{
		{name: "failed", status: commandFailed},
		{name: "unknown", status: commandUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateConfigDir(t)
			desktop := NewDesktop(nil)
			desktop.attachDispatcher(newQueuedDispatcher())
			barrierErr := errors.New("barrier executor failed")
			desktop.owner.setExecutor(func(repositoryCommand) (commandStatus, error) {
				return test.status, barrierErr
			})
			t.Cleanup(func() { closeDesktopAndWait(t, desktop) })

			desktop.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			err := desktop.WaitForShutdown(ctx)
			if !errors.Is(err, barrierErr) || !strings.Contains(err.Error(), test.name) {
				t.Fatalf("shutdown error = %v, want %s barrier error", err, test.name)
			}
		})
	}
}

func TestWaitForShutdownJoinsPreviewAndCommandOwnerFailures(t *testing.T) {
	isolateConfigDir(t)
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	ownerErr := errors.New("command owner barrier failure")
	desktop.owner.setExecutor(func(repositoryCommand) (commandStatus, error) {
		return commandFailed, ownerErr
	})
	previewErr := errors.New("private path must not appear")
	desktop.preview.recordDiagnostic(previewDiagnosticSessionClose, previewErr, true)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := desktop.WaitForShutdown(ctx)
	if !errors.Is(err, ownerErr) || !strings.Contains(err.Error(), "session_close=1") || strings.Contains(err.Error(), previewErr.Error()) {
		t.Fatalf("combined shutdown error = %v; want owner cause and sanitized preview summary", err)
	}
}

func TestDesktopBoundsQueuedCommandNoticesAndPublishesLatestNavigation(t *testing.T) {
	isolateConfigDir(t)
	dispatcher := newQueuedDispatcher()
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		desktop.Close()
		select {
		case <-desktop.shutdownDone:
		case <-time.After(2 * time.Second):
			t.Error("command owner did not drain during cleanup")
		}
	})

	for i := 0; i < 40; i++ {
		path := fmt.Sprintf("navigation-%02d", i)
		desktop.startLoad(func(context.Context) (*WorkspaceData, []repoapp.Repository, error) {
			return workspaceFixture(path), nil, nil
		})
	}
	desktop.stateMu.Lock()
	latestID := desktop.activeID
	desktop.stateMu.Unlock()
	if latestID == 0 {
		t.Fatal("latest navigation was not accepted")
	}
	awaitCommand(t, desktop.owner, latestID)
	for attempts := 0; attempts < 50; attempts++ {
		if desktop.workspace != nil && desktop.workspace.Repository.Path == "navigation-39" && !desktop.loading {
			break
		}
		awaitUpdate(t, dispatcher)()
	}
	if queued := len(dispatcher.updates); queued > 1 {
		t.Fatalf("coalesced UI queue contains %d notifications, want at most one", queued)
	}
	if desktop.workspace == nil || desktop.workspace.Repository.Path != "navigation-39" || desktop.loading {
		t.Fatalf("latest navigation state = %#v, loading=%v", desktop.workspace, desktop.loading)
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

func closeDesktopAndWait(t *testing.T, desktop *Desktop) {
	t.Helper()
	desktop.Close()
	select {
	case <-desktop.shutdownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("command owner did not drain")
	}
	select {
	case <-desktop.preview.done:
	case <-time.After(2 * time.Second):
		t.Fatal("preview session did not drain")
	}
}
