package nativeui

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestHeldCameraSameRepositoryReloadAndDelayedAtoBBackToACallbacks(t *testing.T) {
	isolateConfigDir(t)
	firstPath := filepath.Join(t.TempDir(), "first repository")
	secondPath := filepath.Join(t.TempDir(), "second repository")
	for _, path := range []*string{&firstPath, &secondPath} {
		repo := bootstrapCameraTestRepo(t, *path)
		*path = repo.Path
		if err := repo.Close(); err != nil {
			t.Fatal(err)
		}
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		if !desktop.closed {
			closeDesktopAndWait(t, desktop)
		}
	})
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	open := func(path string) uint64 {
		desktop.openRepository(path)
		desktop.stateMu.Lock()
		id := desktop.activeID
		desktop.stateMu.Unlock()
		awaitCommand(t, desktop.owner, id)
		return id
	}
	initialID := open(firstPath)
	awaitUpdate(t, dispatcher)()
	desktop.stateMu.Lock()
	activeID := desktop.activeID
	desktop.stateMu.Unlock()
	if activeID != 0 || desktop.workspace == nil {
		t.Fatalf("initial repository did not publish: active=%d workspace=%#v", activeID, desktop.workspace)
	}
	tester.Frame()

	started, release := make(chan struct{}), make(chan struct{})
	var gateOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	secondStarted, releaseSecond := make(chan struct{}), make(chan struct{})
	var secondGateOnce, releaseSecondOnce sync.Once
	t.Cleanup(func() { releaseSecondOnce.Do(func() { close(releaseSecond) }) })
	secondView := service.Viewport{X: 83, Y: 19, Zoom: 1.8}
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			switch command.camera {
			case service.Viewport{X: 61, Y: -35, Zoom: 1.45}:
				gateOnce.Do(func() {
					close(started)
					<-release
				})
			case secondView:
				secondGateOnce.Do(func() {
					close(secondStarted)
					<-releaseSecond
				})
			}
		}
		return realExecute(command)
	})
	firstView := service.Viewport{X: 61, Y: -35, Zoom: 1.45}
	desktop.page = canvasPage
	desktop.changeCamera(firstView)
	desktop.stateMu.Lock()
	cameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitSignal(t, started, "held camera save before same-repository reload")
	desktop.openRepository(firstPath)
	desktop.stateMu.Lock()
	sameRepoLoadID := desktop.activeID
	desktop.stateMu.Unlock()
	if !desktop.loading {
		t.Fatal("same-repository reload was not pending behind the held save")
	}
	desktop.changeCamera(service.Viewport{X: -1, Y: -2, Zoom: 0.5})
	desktop.stateMu.Lock()
	currentCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	if desktop.workspace.Viewport != firstView || currentCameraID != cameraID {
		t.Fatalf("camera input was accepted during pending reload: viewport=%#v command=%d", desktop.workspace.Viewport, currentCameraID)
	}
	releaseOnce.Do(func() { close(release) })
	awaitCommand(t, desktop.owner, cameraID)
	awaitCommand(t, desktop.owner, sameRepoLoadID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace == nil || !cameraTestPathsSameFile(firstPath, cameraWorkspacePath(desktop.workspace)) || desktop.workspace.Viewport != firstView || !desktop.workspace.ViewportSaved {
		t.Fatalf("same-repository reload did not restore held camera (%s): %#v",
			cameraTestPathDetails(firstPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace)
	}
	tester.Frame()

	desktop.changeCamera(secondView)
	desktop.stateMu.Lock()
	secondCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitSignal(t, secondStarted, "held second camera save before repository switch")
	desktop.openRepository(secondPath)
	desktop.stateMu.Lock()
	secondLoadID := desktop.activeID
	desktop.stateMu.Unlock()
	releaseSecondOnce.Do(func() { close(releaseSecond) })
	awaitCommand(t, desktop.owner, secondCameraID)
	awaitCommand(t, desktop.owner, secondLoadID)
	desktop.backToRecent()
	desktop.stateMu.Lock()
	recentLoadID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, secondLoadID)
	awaitCommand(t, desktop.owner, recentLoadID)
	if desktop.workspace == nil || !cameraTestPathsSameFile(firstPath, cameraWorkspacePath(desktop.workspace)) || !desktop.loading {
		t.Fatalf("Back did not retain current workspace while callbacks were delayed (%s): loading=%t workspace=%#v",
			cameraTestPathDetails(firstPath, cameraWorkspacePath(desktop.workspace)), desktop.loading, desktop.workspace)
	}
	finalLoadID := open(firstPath)
	awaitCommand(t, desktop.owner, finalLoadID)
	// All pending outcomes share the delayed one-slot callback. It must reconcile
	// only the current A load, not publish B or the intermediate recent state.
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	tester.Frame()
	if desktop.loading || desktop.workspace == nil || !cameraTestPathsSameFile(firstPath, cameraWorkspacePath(desktop.workspace)) || desktop.workspace.Viewport != secondView {
		t.Fatalf("delayed A→B→Back→A callbacks published stale state (%s): loading=%t workspace=%#v",
			cameraTestPathDetails(firstPath, cameraWorkspacePath(desktop.workspace)), desktop.loading, desktop.workspace)
	}
	if got, err := (&service.ImageService{}).GetViewport(firstPath); err != nil || got == nil || *got != secondView {
		t.Fatalf("delayed callbacks changed first repository camera: %#v, %v", got, err)
	}
	if got, err := (&service.ImageService{}).GetViewport(secondPath); err != nil || got != nil {
		t.Fatalf("delayed callbacks wrote camera to second repository: %#v, %v", got, err)
	}
	if initialID == sameRepoLoadID || sameRepoLoadID == finalLoadID {
		t.Fatalf("navigation generations were reused: initial=%d reload=%d final=%d", initialID, sameRepoLoadID, finalLoadID)
	}
}
