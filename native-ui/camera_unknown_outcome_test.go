package nativeui

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestUnknownCameraOutcomeRequiresExplicitRetryBeforeNavigation(t *testing.T) {
	isolateConfigDir(t)
	firstPath := filepath.Join(t.TempDir(), "unknown camera repository")
	firstRepo := bootstrapCameraTestRepo(t, firstPath)
	firstPath = firstRepo.Path
	if err := firstRepo.Close(); err != nil {
		t.Fatal(err)
	}
	secondPath := filepath.Join(t.TempDir(), "navigation target repository")
	secondRepo := bootstrapCameraTestRepo(t, secondPath)
	secondPath = secondRepo.Path
	if err := secondRepo.Close(); err != nil {
		t.Fatal(err)
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: 4, Y: -8, Zoom: 1.2}
	if err := serviceAPI.SetViewport(firstPath, previous); err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	desktop.openRepository(firstPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.page = canvasPage
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Viewport != previous || !desktop.workspace.ViewportSaved {
		t.Fatalf("test repository did not open with its durable camera: %#v", desktop.workspace)
	}

	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	var callsMu sync.Mutex
	calls := 0
	navigationCalls := 0
	serviceExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand {
			callsMu.Lock()
			navigationCalls++
			callsMu.Unlock()
		}
		if command.kind != setCameraCommand {
			return serviceExecute(command)
		}
		callsMu.Lock()
		calls++
		call := calls
		callsMu.Unlock()
		if call == 1 {
			close(started)
			<-release
		}
		status, err := serviceExecute(command)
		if call == 1 && status == commandSucceeded {
			// The write committed. Simulate losing its acknowledgement so the
			// UI must use the conservative unknown-outcome recovery policy.
			return commandUnknown, errors.New("camera save acknowledgement was lost")
		}
		return status, err
	})

	want := service.Viewport{X: 72, Y: -39, Zoom: 1.55}
	desktop.changeCamera(want)
	desktop.stateMu.Lock()
	unknownID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitSignal(t, started, "camera save before lost acknowledgement")
	initialWorkspace := desktop.workspace
	initialGeneration := desktop.generation
	tester.Frame()
	if slot := desktop.owner.CurrentCameraOutcome(); slot.ID != unknownID || slot.Terminal ||
		desktop.cameraStatus != "Saving camera…" || tester.HasText("Camera saved.") {
		t.Fatalf("in-flight write was reported as successful before acknowledgement: slot=%#v status=%q texts=%q",
			slot, desktop.cameraStatus, tester.Texts())
	}
	if got, err := serviceAPI.GetViewport(firstPath); err != nil || got == nil || *got != previous {
		t.Fatalf("pending viewport altered SQLite before the held save: got=%#v err=%v want=%#v", got, err, previous)
	}
	// Queue navigation while the save is still running. Its dependency must
	// block it if the save completes with an unknown outcome.
	desktop.openRepository(secondPath)
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	if navigationID == 0 || !desktop.loading || desktop.workspace != initialWorkspace || desktop.page != canvasPage {
		t.Fatalf("dependent navigation was not retained while camera save ran: id=%d loading=%v workspaceSame=%v page=%v",
			navigationID, desktop.loading, desktop.workspace == initialWorkspace, desktop.page)
	}
	releaseOnce.Do(func() { close(release) })
	awaitCommand(t, desktop.owner, unknownID)
	awaitCommand(t, desktop.owner, navigationID)
	awaitCameraStatus(t, desktop, dispatcher, tester,
		"Camera not saved: save outcome is unknown. Retry a camera save before navigating.")
	if !strings.Contains(desktop.cameraStatus, "outcome is unknown") || !tester.HasText("outcome is unknown") {
		t.Fatalf("unknown camera result was not shown: status=%q texts=%q", desktop.cameraStatus, tester.Texts())
	}
	if desktop.workspace == nil {
		t.Fatal("unknown camera result cleared the mounted workspace")
	}
	if desktop.workspace != initialWorkspace || desktop.workspace.Viewport != want || desktop.page != canvasPage ||
		desktop.loading || committedCanvasBounds(t, tester).W <= 0 {
		t.Fatalf("unknown camera result replaced or stranded the mounted workspace view: workspace=%#v page=%v loading=%v texts=%q",
			desktop.workspace, desktop.page, desktop.loading, tester.Texts())
	}
	if got, err := serviceAPI.GetViewport(firstPath); err != nil || got == nil || *got != want {
		t.Fatalf("lost-acknowledgement fixture did not commit its real SQLite write: %#v, %v; want %#v", got, err, want)
	}
	callsMu.Lock()
	callCount := calls
	callsMu.Unlock()
	if callCount != 1 {
		t.Fatalf("unknown camera result triggered an automatic retry: calls=%d", callCount)
	}
	if desktop.generation != initialGeneration+1 {
		t.Fatalf("dependent navigation was not accepted exactly once: generation=%d initial=%d", desktop.generation, initialGeneration)
	}
	if !strings.Contains(desktop.cameraStatus, "outcome is unknown") || !tester.HasText("outcome is unknown") {
		t.Fatalf("blocked dependent navigation hid the unknown status: status=%q texts=%q", desktop.cameraStatus, tester.Texts())
	}
	callsMu.Lock()
	callCount = calls
	navigations := navigationCalls
	callsMu.Unlock()
	if callCount != 1 {
		t.Fatalf("blocked dependent navigation retried the camera implicitly: calls=%d", callCount)
	}
	if navigations != 0 {
		t.Fatalf("navigation dependency executed despite unknown camera outcome: calls=%d", navigations)
	}

	// A fresh camera input is the deliberate same-repository reconciliation.
	desktop.changeCamera(want)
	desktop.stateMu.Lock()
	retryID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, retryID)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	callsMu.Lock()
	callCount = calls
	navigations = navigationCalls
	callsMu.Unlock()
	if callCount != 2 {
		t.Fatalf("explicit retry was not exactly one additional save: calls=%d", callCount)
	}
	if navigations != 0 {
		t.Fatalf("explicit camera retry implicitly resumed old navigation: calls=%d", navigations)
	}
	if got, err := serviceAPI.GetViewport(firstPath); err != nil || got == nil || *got != want {
		t.Fatalf("retry did not leave the expected durable SQLite camera: %#v, %v; want %#v", got, err, want)
	}

	desktop.openRepository(secondPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || !cameraTestPathsSameFile(secondPath, cameraWorkspacePath(desktop.workspace)) || desktop.loading {
		t.Fatalf("navigation did not proceed after explicit same-repository recovery (%s): workspace=%#v loading=%v",
			cameraTestPathDetails(secondPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace, desktop.loading)
	}
	callsMu.Lock()
	navigations = navigationCalls
	callsMu.Unlock()
	if navigations != 1 {
		t.Fatalf("explicit post-recovery navigation did not execute once: calls=%d", navigations)
	}
}
