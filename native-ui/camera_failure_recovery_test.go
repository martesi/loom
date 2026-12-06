package nativeui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestCameraFailureBlocksSameRepositoryReopenUntilRecovery(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: -5, Y: 14, Zoom: 1.25}
	if err := serviceAPI.SetViewport(repositoryPath, previous); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 900, 640)
	open := func() {
		desktop.openRepository(repositoryPath)
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
	}
	open()
	if desktop.workspace == nil || desktop.workspace.Viewport != previous || !desktop.workspace.ViewportSaved {
		t.Fatalf("repository did not load the durable camera: %#v", desktop.workspace)
	}
	desktop.changeCamera(service.Viewport{X: 17, Y: 3, Zoom: 0})
	desktop.stateMu.Lock()
	cameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, cameraID)
	generation, workspace := desktop.generation, desktop.workspace
	open()
	if desktop.generation != generation || desktop.workspace != workspace {
		t.Fatalf("camera failure did not block unsafe reopen: generation=%d/%d workspaceSame=%v",
			desktop.generation, generation, desktop.workspace == workspace)
	}
	if !strings.Contains(desktop.cameraStatus, "Camera not saved:") {
		t.Fatalf("same-repository reload hid failed accepted camera input: %q", desktop.cameraStatus)
	}
	if !tester.HasText("Camera not saved:") {
		t.Fatalf("failed camera status was not visible after the blocked reopen: %q", tester.Texts())
	}
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != previous {
		t.Fatalf("failed camera changed the durable viewport: %#v, %v; want %#v", got, err, previous)
	}

	recovered := service.Viewport{X: 21, Y: -34, Zoom: 1.4}
	desktop.changeCamera(recovered)
	desktop.stateMu.Lock()
	retryID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, retryID)
	awaitUpdate(t, dispatcher)()
	tester.Frame()
	if desktop.cameraStatus != "Camera saved." || !tester.HasText("Camera saved.") {
		t.Fatalf("explicit camera retry did not recover the UI: status=%q texts=%q", desktop.cameraStatus, tester.Texts())
	}
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != recovered {
		t.Fatalf("explicit camera retry did not recover SQLite: %#v, %v; want %#v", got, err, recovered)
	}
	open()
	if desktop.generation != generation+1 {
		t.Fatalf("reopen after recovery did not advance navigation generation once: generation=%d failed-generation=%d",
			desktop.generation, generation)
	}
	if desktop.workspace == nil || desktop.workspace.Repository.Path != repositoryPath ||
		desktop.workspace.Viewport != recovered || !desktop.workspace.ViewportSaved {
		t.Fatalf("reopen after successful recovery did not load the saved camera: %#v", desktop.workspace)
	}
}
