package nativeui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

type cameraNoticeObservation struct {
	beforeSlot currentCommandOutcome
	afterSlot  currentCommandOutcome
	beforeID   uint64
	afterID    uint64
}

func TestCloseWaitsForHeldCameraFailureWithoutPublishingStaleStatus(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "not a repository directory")
	if err := os.WriteFile(repositoryPath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		if !desktop.closed {
			closeDesktopAndWait(t, desktop)
		}
	})
	desktop.workspace = &WorkspaceData{
		Repository: repoapp.Repository{Path: repositoryPath},
		Canvas:     &service.CanvasData{},
		Viewport:   service.Viewport{Zoom: 1},
	}
	desktop.page = canvasPage
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	serviceExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			close(started)
			<-release
		}
		return serviceExecute(command)
	})
	desktop.changeCamera(service.Viewport{X: 9, Y: 11, Zoom: 1.1})
	awaitSignal(t, started, "held real viewport service call")
	desktop.Close()
	finished := make(chan error, 1)
	go func() { finished <- desktop.WaitForShutdown(context.Background()) }()
	select {
	case err := <-finished:
		t.Fatalf("shutdown returned before held camera failure completed: %v", err)
	default:
	}
	releaseOnce.Do(func() { close(release) })
	var shutdownErr error
	select {
	case shutdownErr = <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not observe the camera failure")
	}
	if shutdownErr == nil || !strings.Contains(shutdownErr.Error(), "accepted repository command") {
		t.Fatalf("shutdown error = %v, want accepted camera failure", shutdownErr)
	}
	if desktop.cameraStatus != "Saving camera…" {
		t.Fatalf("closed desktop published stale camera status: %q", desktop.cameraStatus)
	}
	if contents, err := os.ReadFile(repositoryPath); err != nil || string(contents) != "fixture" {
		t.Fatalf("failed camera operation changed its target: %q, %v", contents, err)
	}
}

func TestRejectedCameraSaveStaysVisibleAsNotSaved(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: 4, Y: 5, Zoom: 1.25}
	if err := serviceAPI.SetViewport(repositoryPath, previous); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{
		Repository: repoapp.Repository{Path: repositoryPath},
		Canvas:     &service.CanvasData{},
		Viewport:   previous,
	}
	desktop.page = canvasPage

	rejected := service.Viewport{X: 17, Y: -9, Zoom: 0}
	desktop.changeCamera(rejected)
	tester := ui.NewTester(desktop.View, 900, 640)
	tester.Frame()
	if desktop.workspace.Viewport != rejected || !strings.Contains(desktop.cameraStatus, "Camera not saved:") || !tester.HasText("Camera not saved:") {
		t.Fatalf("rejected save state = viewport:%#v status:%q texts:%q", desktop.workspace.Viewport, desktop.cameraStatus, tester.Texts())
	}
	desktop.page = assetsPage
	tester.Frame()
	if !tester.HasText("Camera not saved:") {
		t.Fatalf("camera failure disappeared after leaving Canvas: %q", tester.Texts())
	}
	got, err := serviceAPI.GetViewport(repositoryPath)
	if err != nil || got == nil || *got != previous {
		t.Fatalf("rejected save changed existing durable view: %#v, %v; want %#v", got, err, previous)
	}
}

func TestRejectedCameraQueueIsVisibleAndKeepsCurrentView(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	t.Cleanup(func() {
		if !desktop.closed {
			closeDesktopAndWait(t, desktop)
		}
	})
	desktop.owner.Shutdown("test")
	desktop.workspace = &WorkspaceData{
		Repository: repoapp.Repository{Path: repositoryPath},
		Canvas:     &service.CanvasData{},
		Viewport:   service.Viewport{Zoom: 1},
	}
	desktop.page = canvasPage
	want := service.Viewport{X: -12, Y: 33, Zoom: 1.5}
	desktop.changeCamera(want)
	tester := ui.NewTester(desktop.View, 900, 640)
	tester.Frame()
	if desktop.workspace.Viewport != want || !strings.Contains(desktop.cameraStatus, "Camera not saved:") || !tester.HasText("Camera not saved:") {
		t.Fatalf("rejected queue state = viewport:%#v status:%q texts:%q", desktop.workspace.Viewport, desktop.cameraStatus, tester.Texts())
	}
	closeDesktopAndWait(t, desktop)
}

func TestCoalescedCameraOutcomeSurvivesFailedRepositorySwitch(t *testing.T) {
	for _, saveFailure := range []bool{false, true} {
		name := "save succeeds"
		if saveFailure {
			name = "save fails"
		}
		t.Run(name, func(t *testing.T) {
			isolateConfigDir(t)
			repositoryPath := filepath.Join(t.TempDir(), "current repository")
			repo := bootstrapCameraTestRepo(t, repositoryPath)
			repositoryPath = repo.Path
			if err := repo.Close(); err != nil {
				t.Fatal(err)
			}
			invalidTarget := filepath.Join(t.TempDir(), "not a repository directory")
			if err := os.WriteFile(invalidTarget, []byte("fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
			desktop := NewDesktop(nil)
			dispatcher := newQueuedDispatcher()
			desktop.attachDispatcher(dispatcher)
			t.Cleanup(func() {
				if !desktop.closed {
					closeDesktopAndWait(t, desktop)
				}
			})
			desktop.openRepository(repositoryPath)
			awaitDesktopLoad(t, desktop, dispatcher)
			desktop.page = canvasPage
			tester := ui.NewTester(desktop.View, 1000, 700)
			tester.Frame()

			started, release := make(chan struct{}), make(chan struct{})
			var gateOnce, releaseOnce sync.Once
			t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
			realExecute := desktop.executeRepositoryCommand
			desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
				if command.kind == setCameraCommand {
					gateOnce.Do(func() {
						close(started)
						<-release
					})
				}
				return realExecute(command)
			})
			viewport := service.Viewport{X: 41, Y: -28, Zoom: 1.6}
			if saveFailure {
				viewport.Zoom = 0
			}
			desktop.changeCamera(viewport)
			desktop.stateMu.Lock()
			cameraID := desktop.cameraCommandID
			desktop.stateMu.Unlock()
			awaitSignal(t, started, "held camera command")
			desktop.openRepositoryForSwitch(invalidTarget)
			desktop.stateMu.Lock()
			navigationID := desktop.activeID
			desktop.stateMu.Unlock()
			releaseOnce.Do(func() { close(release) })
			awaitCommand(t, desktop.owner, cameraID)
			awaitCommand(t, desktop.owner, navigationID)
			awaitUpdate(t, dispatcher)()
			tester.Frame()

			if desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != repositoryPath {
				t.Fatalf("failed switch replaced or stranded the current workspace (%s): loading=%t workspace=%#v",
					cameraTestPathDetails(repositoryPath, cameraWorkspacePath(desktop.workspace)), desktop.loading, desktop.workspace)
			}
			if !strings.Contains(desktop.errorText, "Repository switch failed") || !tester.HasText("Repository switch failed") {
				t.Fatalf("failed switch status missing: error=%q texts=%q", desktop.errorText, tester.Texts())
			}
			if saveFailure {
				if !strings.Contains(desktop.cameraStatus, "Camera not saved:") || !tester.HasText("Camera not saved:") {
					t.Fatalf("coalesced camera failure was lost: status=%q texts=%q", desktop.cameraStatus, tester.Texts())
				}
				if got, err := (&service.ImageService{}).GetViewport(repositoryPath); err != nil || got != nil {
					t.Fatalf("failed camera save changed SQLite: %#v, %v", got, err)
				}
				return
			}
			if desktop.cameraStatus != "Camera saved." || desktop.workspace.Viewport != viewport {
				t.Fatalf("coalesced camera success was lost: status=%q viewport=%#v", desktop.cameraStatus, desktop.workspace.Viewport)
			}
			got, err := (&service.ImageService{}).GetViewport(repositoryPath)
			if err != nil || got == nil || *got != viewport {
				t.Fatalf("held real service save = %#v, %v; want %#v", got, err, viewport)
			}
		})
	}
}

func TestOlderCameraFailureDoesNotHideNewerQueueRejectionAndQueueRecovers(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: 2, Y: 3, Zoom: 1.1}
	if err := serviceAPI.SetViewport(repositoryPath, previous); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	noticeObservations := make(chan cameraNoticeObservation, 16)
	dispatcher.wrapUpdate = func(update func()) func() {
		return func() {
			beforeSlot := desktop.owner.CurrentCameraOutcome()
			desktop.stateMu.Lock()
			beforeID := desktop.cameraCommandID
			desktop.stateMu.Unlock()
			update()
			afterSlot := desktop.owner.CurrentCameraOutcome()
			desktop.stateMu.Lock()
			afterID := desktop.cameraCommandID
			desktop.stateMu.Unlock()
			if beforeSlot.Terminal && (beforeID == 0 || beforeSlot.ID == beforeID) {
				noticeObservations <- cameraNoticeObservation{beforeSlot, afterSlot, beforeID, afterID}
			}
		}
	}
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		if !desktop.closed {
			closeDesktopAndWait(t, desktop)
		}
	})
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.page = canvasPage
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Frame()

	started, release := make(chan struct{}), make(chan struct{})
	var gateOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			gateOnce.Do(func() {
				close(started)
				<-release
			})
		}
		return realExecute(command)
	})
	desktop.changeCamera(service.Viewport{X: 200, Y: 300, Zoom: 0})
	desktop.stateMu.Lock()
	failedCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	failedCameraDone := desktop.owner.completion(failedCameraID)
	awaitSignal(t, started, "older camera save gate")
	commandDone := make([]<-chan struct{}, 0, commandQueueLimit)
	for index := 0; index < commandQueueLimit; index++ {
		id, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: fmt.Sprintf("queue-%d", index)})
		if !accepted {
			t.Fatalf("queue accepted only %d filler commands", index)
		}
		commandDone = append(commandDone, desktop.owner.completion(id))
	}
	latest := service.Viewport{X: -80, Y: 61, Zoom: 1.7}
	desktop.changeCamera(latest)
	tester.Frame()
	if !strings.Contains(desktop.cameraStatus, "Camera not saved: save queue is unavailable.") {
		t.Fatalf("queue rejection status = %q", desktop.cameraStatus)
	}
	if !tester.HasText("Camera not saved:") {
		t.Fatalf("queue rejection was not visible: %q", tester.Texts())
	}
	if desktop.workspace == nil || desktop.workspace.Viewport != latest {
		t.Fatalf("queue-rejected latest camera input was not retained in the mounted view: %#v", desktop.workspace)
	}
	releaseOnce.Do(func() { close(release) })
	awaitCompletion(t, failedCameraDone, "older failed camera")
	if slot := desktop.owner.CurrentCameraOutcome(); slot.ID != failedCameraID || !slot.Terminal || slot.Outcome.Status != commandFailed {
		t.Fatalf("older camera failure did not reach its terminal outcome: %#v", slot)
	}
	for index, done := range commandDone {
		awaitCompletion(t, done, fmt.Sprintf("queue filler %d", index))
	}
	for index := 0; index < commandHistoryLimit+32; index++ {
		id, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: fmt.Sprintf("overflow-%d", index)})
		if !accepted {
			t.Fatalf("overflow command %d was rejected", index)
		}
		awaitCommand(t, desktop.owner, id)
	}
	if slot := desktop.owner.CurrentCameraOutcome(); slot.ID != failedCameraID || !slot.Terminal || slot.Outcome.Status != commandFailed {
		t.Fatalf("current camera slot was pruned by later commands: %#v", slot)
	}
	awaitCameraNotice(t, dispatcher, noticeObservations, failedCameraID, commandFailed, false)
	tester.Frame()
	if !strings.Contains(desktop.cameraStatus, "Camera not saved: save queue is unavailable.") {
		t.Fatalf("older failure overwrote newer queue rejection: %q", desktop.cameraStatus)
	}
	if !tester.HasText("Camera not saved: save queue is unavailable.") {
		t.Fatalf("older failure hid the newer queue rejection from the rendered Canvas: %q", tester.Texts())
	}
	if desktop.workspace == nil || desktop.workspace.Viewport != latest {
		t.Fatalf("owner notice changed the latest rejected input view: %#v", desktop.workspace)
	}
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != previous {
		t.Fatalf("failed and rejected camera inputs changed SQLite: %#v, %v", got, err)
	}

	desktop.changeCamera(latest)
	desktop.stateMu.Lock()
	recoveredID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, recoveredID)
	awaitCameraNotice(t, dispatcher, noticeObservations, recoveredID, commandSucceeded, true)
	tester.Frame()
	got, err := serviceAPI.GetViewport(repositoryPath)
	if err != nil || got == nil || *got != latest || desktop.workspace.Viewport != latest || desktop.cameraStatus != "Camera saved." {
		t.Fatalf("camera queue did not recover: saved=%#v err=%v workspace=%#v status=%q", got, err, desktop.workspace.Viewport, desktop.cameraStatus)
	}
}

func awaitCameraNotice(t *testing.T, dispatcher *queuedDispatcher, observations <-chan cameraNoticeObservation, id uint64, status commandStatus, acknowledged bool) {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case update := <-dispatcher.updates:
			update()
		case observation := <-observations:
			beforeMatches := observation.beforeSlot.ID == id && observation.beforeSlot.Terminal && observation.beforeSlot.Outcome.Status == status
			afterMatches := observation.afterSlot.ID == id && observation.afterSlot.Terminal && observation.afterSlot.Outcome.Status == status
			if beforeMatches && ((!acknowledged && observation.beforeID == 0 && observation.afterID == 0 && afterMatches) ||
				(acknowledged && observation.beforeID == id && observation.afterID == 0 && observation.afterSlot.ID == 0)) {
				return
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for camera owner notice: id=%d status=%s acknowledged=%t", id, status, acknowledged)
			return
		}
	}
}

func TestBackWaitsForCameraFailureAndKeepsWorkspaceMounted(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: -9, Y: 18, Zoom: 1.3}
	if err := serviceAPI.SetViewport(repositoryPath, previous); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() {
		if !desktop.closed {
			closeDesktopAndWait(t, desktop)
		}
	})
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.page = canvasPage
	mountedWorkspace := desktop.workspace
	if mountedWorkspace == nil || mountedWorkspace.Viewport != previous || !mountedWorkspace.ViewportSaved {
		t.Fatalf("Back fixture did not load its durable camera: %#v", mountedWorkspace)
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Frame()
	started, release := make(chan struct{}), make(chan struct{})
	var once, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	execute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			once.Do(func() {
				close(started)
				<-release
			})
		}
		return execute(command)
	})
	desktop.changeCamera(service.Viewport{X: 8, Y: 13, Zoom: 0})
	desktop.stateMu.Lock()
	cameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitSignal(t, started, "held invalid camera save")
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("click Recent while camera save is pending: %v; texts=%q", err, tester.Texts())
	}
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	if desktop.workspace == nil || !desktop.loading {
		t.Fatalf("Back cleared the workspace before the camera result: loading=%t workspace=%#v", desktop.loading, desktop.workspace)
	}
	if slot := desktop.owner.CurrentNavigationOutcome(); slot.ID != navigationID || slot.Terminal ||
		slot.Transition.kind != navigationBackToRecent {
		t.Fatalf("Recent did not queue the expected pending navigation: %#v", slot)
	}
	releaseOnce.Do(func() { close(release) })
	awaitCommand(t, desktop.owner, cameraID)
	awaitCommand(t, desktop.owner, navigationID)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleButton, "Recent"); !ok {
		t.Fatalf("Recent is not hit-testable while the failed navigation is awaiting its UI wake: %q", tester.Texts())
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("click Recent to reconcile the terminal failed intent: %v", err)
	}
	desktop.stateMu.Lock()
	reconciledActiveID := desktop.activeID
	desktop.stateMu.Unlock()
	if reconciledActiveID != 0 || desktop.workspace == nil || desktop.loading {
		t.Fatalf("repeated Back did not reconcile the failed dependent intent: active=%d previous=%d loading=%v workspace=%#v",
			reconciledActiveID, navigationID, desktop.loading, desktop.workspace)
	}
	if outcome, ok := desktop.owner.Outcome(navigationID); !ok || outcome.Status != commandBlocked {
		t.Fatalf("failed Back outcome was not retained as blocked: %#v, retained=%v", outcome, ok)
	}
	tester.Frame()
	if desktop.loading || desktop.workspace == nil || desktop.workspace.Repository.Path != repositoryPath {
		t.Fatalf("failed Back lost the current workspace (%s): loading=%t workspace=%#v",
			cameraTestPathDetails(repositoryPath, cameraWorkspacePath(desktop.workspace)), desktop.loading, desktop.workspace)
	}
	if desktop.workspace != mountedWorkspace || desktop.page != canvasPage {
		t.Fatalf("failed Back replaced the mounted view: workspaceSame=%v page=%v", desktop.workspace == mountedWorkspace, desktop.page)
	}
	if !strings.Contains(desktop.cameraStatus, "Camera not saved:") || !tester.HasText("Camera not saved:") {
		t.Fatalf("failed Back did not preserve visible camera warning: camera=%q error=%q text=%q", desktop.cameraStatus, desktop.errorText, tester.Texts())
	}
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != previous {
		t.Fatalf("failed Back camera save changed SQLite: %#v, %v; want %#v", got, err, previous)
	}
	failedGeneration, failedActiveID, failedWorkspace, failedSelection := desktop.generation, desktop.activeID, desktop.workspace, desktop.selectedID
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("click Recent again after the failed save: %v", err)
	}
	if desktop.generation != failedGeneration || desktop.activeID != failedActiveID || desktop.loading ||
		desktop.workspace != failedWorkspace || desktop.selectedID != failedSelection {
		t.Fatalf("repeated Back changed failed navigation state: generation=%d active=%d loading=%v workspaceSame=%v selection=%d",
			desktop.generation, desktop.activeID, desktop.loading, desktop.workspace == failedWorkspace, desktop.selectedID)
	}

	recoveredView := service.Viewport{X: 21, Y: -34, Zoom: 1.4}
	desktop.changeCamera(recoveredView)
	desktop.stateMu.Lock()
	recoveredCameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, recoveredCameraID)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != recoveredView {
		t.Fatalf("camera recovery did not persist before Back: %#v, %v; want %#v", got, err, recoveredView)
	}
	if err := tester.Click("Recent"); err != nil {
		t.Fatalf("click Recent after camera recovery: %v", err)
	}
	desktop.stateMu.Lock()
	recoveredBackID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, recoveredBackID)
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
	if desktop.workspace != nil || desktop.loading {
		t.Fatalf("successful Back after camera recovery retained workspace: %#v loading=%v", desktop.workspace, desktop.loading)
	}
}
