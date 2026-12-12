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

func TestCameraFailureBlocksSameRepositoryReopenUntilRecovery(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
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
	tester := ui.NewTester(desktop.View, float32(900), float32(640))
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

	desktop.page = canvasPage
	tester.Frame()
	recovered := service.Viewport{X: 21, Y: -34, Zoom: 1.4}
	desktop.changeCamera(recovered)
	desktop.stateMu.Lock()
	retryID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitCommand(t, desktop.owner, retryID)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
	if got, err := serviceAPI.GetViewport(repositoryPath); err != nil || got == nil || *got != recovered {
		t.Fatalf("explicit camera retry did not recover SQLite: %#v, %v; want %#v", got, err, recovered)
	}
	open()
	if desktop.generation != generation+1 {
		t.Fatalf("reopen after recovery did not advance navigation generation once: generation=%d failed-generation=%d",
			desktop.generation, generation)
	}
	if desktop.workspace == nil || !cameraTestPathsSameFile(repositoryPath, cameraWorkspacePath(desktop.workspace)) ||
		desktop.workspace.Viewport != recovered || !desktop.workspace.ViewportSaved {
		t.Fatalf("reopen after recovery did not load the saved camera (%s): %#v",
			cameraTestPathDetails(repositoryPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace)
	}
}

func TestStaleRepositoryCameraOutcomeDoesNotAffectCurrentWorkspace(t *testing.T) {
	isolateConfigDir(t)
	previousPath := filepath.Join(t.TempDir(), "previous repository")
	currentPath := filepath.Join(t.TempDir(), "current repository")
	targetPath := filepath.Join(t.TempDir(), "target repository")
	for _, path := range []*string{&previousPath, &currentPath, &targetPath} {
		repo := bootstrapCameraTestRepo(t, *path)
		*path = repo.Path
		if err := repo.Close(); err != nil {
			t.Fatal(err)
		}
	}
	serviceAPI := &service.ImageService{}
	currentView := service.Viewport{X: 30, Y: -17, Zoom: 1.35}
	if err := serviceAPI.SetViewport(currentPath, currentView); err != nil {
		t.Fatal(err)
	}
	targetView := service.Viewport{X: -21, Y: 16, Zoom: 1.45}
	if err := serviceAPI.SetViewport(targetPath, targetView); err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(900), float32(640))
	desktop.openRepository(targetPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	desktop.openRepository(currentPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.page = canvasPage
	tester.Frame()
	if desktop.workspace == nil || !cameraTestPathsSameFile(currentPath, cameraWorkspacePath(desktop.workspace)) ||
		desktop.workspace.Viewport != currentView || desktop.cameraStatus != "Camera saved." {
		t.Fatalf("current repository did not open with its durable camera (%s): workspace=%#v status=%q",
			cameraTestPathDetails(currentPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace, desktop.cameraStatus)
	}
	initialGeneration, currentWorkspace := desktop.generation, desktop.workspace

	// Inject a terminal failure tagged with another repository while the
	// current workspace is mounted. Normal owner sequencing cannot produce this
	// state: a real pending camera dependency blocks navigation on failure. This
	// defensive fixture verifies that a stale outcome cannot block a current
	// workspace switch; the following test covers the reachable pending path.
	failedID, accepted := desktop.owner.Accept(repositoryCommand{
		kind: setCameraCommand, session: previousPath + "#7", targetPath: previousPath,
		camera: service.Viewport{X: 8, Y: 9, Zoom: 0},
	})
	if !accepted {
		t.Fatal("stale repository camera outcome fixture was rejected")
	}
	desktop.cameraCommandID = failedID
	desktop.cameraCommandPath = previousPath
	awaitCommand(t, desktop.owner, failedID)
	slot := desktop.owner.CurrentCameraOutcome()
	if slot.ID != failedID || !slot.Terminal || slot.Outcome.Status != commandFailed {
		t.Fatalf("stale repository failure was not retained before reconciliation: %#v", slot)
	}
	started, releaseNavigation := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseNavigation) }) }
	t.Cleanup(release)
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == navigateCommand && command.navigation.kind == navigationSwitch {
			close(started)
			<-releaseNavigation
		}
		return realExecute(command)
	})
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open workspace repository selector: %v; texts=%q", err, tester.Texts())
	}
	var targetChoice string
	for _, access := range tester.AccessAll() {
		if access.Role == ui.RoleMenuItem && strings.Contains(access.Name, "target repository") &&
			!strings.Contains(access.Name, "Current") {
			targetChoice = access.Name
			break
		}
	}
	if targetChoice == "" {
		t.Fatalf("workspace repository selector has no target choice: accessibility=%#v", tester.AccessAll())
	}
	if err := tester.Click(targetChoice); err != nil {
		t.Fatalf("select target repository %q: %v", targetChoice, err)
	}
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	awaitSignal(t, started, "current-workspace switch with stale camera outcome")
	if navigationID == 0 || desktop.generation != initialGeneration+1 || !desktop.loading || desktop.workspace != currentWorkspace {
		t.Fatalf("stale other-repository failure blocked or replaced the current workspace switch: id=%d generation=%d/%d loading=%v workspaceSame=%v",
			navigationID, desktop.generation, initialGeneration, desktop.loading, desktop.workspace == currentWorkspace)
	}
	if nav := desktop.owner.CurrentNavigationOutcome(); nav.ID != navigationID || nav.Transition.kind != navigationSwitch {
		t.Fatalf("selector did not accept a repository-switch navigation: %#v", nav)
	}
	if retained := desktop.owner.CurrentCameraOutcome(); retained.ID != failedID || !retained.Terminal || retained.Outcome.Status != commandFailed {
		t.Fatalf("switch consumed or replaced the stale camera outcome: %#v", retained)
	}
	release()
	awaitCommand(t, desktop.owner, navigationID)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.loading || desktop.workspace == nil || !cameraTestPathsSameFile(targetPath, cameraWorkspacePath(desktop.workspace)) ||
		desktop.workspace.Viewport != targetView || !desktop.workspace.ViewportSaved ||
		desktop.cameraStatus != "Camera saved." || desktop.page != canvasPage {
		t.Fatalf("switch with stale camera outcome did not publish the target workspace (%s): workspace=%#v loading=%v camera=%q texts=%q",
			cameraTestPathDetails(targetPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace, desktop.loading, desktop.cameraStatus, tester.Texts())
	}
	if tester.HasText("Camera not saved:") {
		t.Fatalf("stale camera failure leaked into the target workspace: %q", tester.Texts())
	}
	if err := openCanvasInJourney(tester); err != nil {
		t.Fatalf("open target camera controls: %v; texts=%q", err, tester.Texts())
	}
	tester.Frame()
	if tester.HasText("Camera saved.") || committedCanvasBounds(t, tester).W <= 0 {
		t.Fatalf("target Canvas did not mount without a persistent success notice: %q", tester.Texts())
	}
	if outcome, ok := desktop.owner.Outcome(navigationID); !ok || outcome.Status != commandSucceeded {
		t.Fatalf("current workspace switch outcome = %#v, retained=%v", outcome, ok)
	}
	if retained := desktop.owner.CurrentCameraOutcome(); retained.ID != failedID || !retained.Terminal || retained.Outcome.Status != commandFailed {
		t.Fatalf("switch incorrectly acknowledged the stale other-repository camera: %#v", retained)
	}
	if got, err := serviceAPI.GetViewport(previousPath); err != nil || got != nil {
		t.Fatalf("failed previous-repository camera changed SQLite: %#v, %v", got, err)
	}
	if got, err := serviceAPI.GetViewport(currentPath); err != nil || got == nil || *got != currentView {
		t.Fatalf("stale failure changed the source repository camera: %#v, %v; want %#v", got, err, currentView)
	}
	if got, err := serviceAPI.GetViewport(targetPath); err != nil || got == nil || *got != targetView {
		t.Fatalf("stale failure changed the target repository camera: %#v, %v; want %#v", got, err, targetView)
	}
}

func TestPendingCameraFailureBlocksRepositorySwitchDependency(t *testing.T) {
	isolateConfigDir(t)
	currentPath := filepath.Join(t.TempDir(), "current repository")
	targetPath := filepath.Join(t.TempDir(), "target repository")
	for _, path := range []*string{&currentPath, &targetPath} {
		repo := bootstrapCameraTestRepo(t, *path)
		*path = repo.Path
		if err := repo.Close(); err != nil {
			t.Fatal(err)
		}
	}
	serviceAPI := &service.ImageService{}
	previous := service.Viewport{X: -13, Y: 24, Zoom: 1.15}
	if err := serviceAPI.SetViewport(currentPath, previous); err != nil {
		t.Fatal(err)
	}

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(900), float32(640))
	desktop.openRepository(targetPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	desktop.openRepository(currentPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.page = canvasPage
	tester.Frame()
	if desktop.workspace == nil || !cameraTestPathsSameFile(currentPath, cameraWorkspacePath(desktop.workspace)) {
		t.Fatalf("current repository did not open (%s): %#v",
			cameraTestPathDetails(currentPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace)
	}
	mountedWorkspace := desktop.workspace
	initialGeneration := desktop.generation
	if got, err := serviceAPI.GetViewport(currentPath); err != nil || got == nil || *got != previous {
		t.Fatalf("current repository camera fixture = %#v, %v; want %#v", got, err, previous)
	}
	if got, err := serviceAPI.GetViewport(targetPath); err != nil || got != nil {
		t.Fatalf("target repository unexpectedly has a camera fixture: %#v, %v", got, err)
	}

	saveStarted, releaseSave := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSave) }) }
	t.Cleanup(release)
	const failureText = "fixture camera save failure while switching repositories"
	realExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			close(saveStarted)
			<-releaseSave
			return commandFailed, errors.New(failureText)
		}
		return realExecute(command)
	})

	desktop.changeCamera(service.Viewport{X: 47, Y: -28, Zoom: 1.6})
	desktop.stateMu.Lock()
	cameraID := desktop.cameraCommandID
	desktop.stateMu.Unlock()
	awaitSignal(t, saveStarted, "camera save before repository switch")
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open workspace repository selector: %v; texts=%q", err, tester.Texts())
	}
	var targetChoice string
	for _, access := range tester.AccessAll() {
		if access.Role == ui.RoleMenuItem && strings.Contains(access.Name, "target repository") &&
			!strings.Contains(access.Name, "Current") {
			targetChoice = access.Name
			break
		}
	}
	if targetChoice == "" {
		t.Fatalf("workspace repository selector has no target choice: accessibility=%#v", tester.AccessAll())
	}
	if err := tester.Click(targetChoice); err != nil {
		t.Fatalf("select target repository %q: %v", targetChoice, err)
	}
	desktop.stateMu.Lock()
	navigationID := desktop.activeID
	desktop.stateMu.Unlock()
	if cameraID == 0 || navigationID == 0 || desktop.generation != initialGeneration+1 ||
		!desktop.loading || desktop.workspace != mountedWorkspace {
		t.Fatalf("repository switch was not held behind the real pending camera save: camera=%d navigation=%d generation=%d initial=%d loading=%v workspaceSame=%v",
			cameraID, navigationID, desktop.generation, initialGeneration, desktop.loading, desktop.workspace == mountedWorkspace)
	}
	if slot := desktop.owner.CurrentNavigationOutcome(); slot.ID != navigationID || slot.Terminal {
		t.Fatalf("navigation was not retained as pending on the real camera dependency: %#v", slot)
	}
	if slot := desktop.owner.CurrentNavigationOutcome(); slot.Transition.kind != navigationSwitch {
		t.Fatalf("repository selector accepted the wrong navigation transition: %#v", slot.Transition)
	}

	release()
	awaitCommand(t, desktop.owner, cameraID)
	awaitCommand(t, desktop.owner, navigationID)
	awaitCameraStatus(t, desktop, dispatcher, tester, "Camera not saved: "+failureText)
	if desktop.workspace != mountedWorkspace || !cameraTestPathsSameFile(currentPath, cameraWorkspacePath(desktop.workspace)) ||
		desktop.loading || !tester.HasText("Camera not saved:") || !tester.HasText("current repository") {
		t.Fatalf("failed pending camera dependency replaced or stranded the mounted workspace (%s): workspace=%#v loading=%v texts=%q",
			cameraTestPathDetails(currentPath, cameraWorkspacePath(desktop.workspace)), desktop.workspace, desktop.loading, tester.Texts())
	}
	if outcome, ok := desktop.owner.Outcome(navigationID); !ok || outcome.Status != commandBlocked {
		t.Fatalf("navigation dependency did not terminate as blocked: %#v, retained=%v", outcome, ok)
	}
	if got, err := serviceAPI.GetViewport(currentPath); err != nil || got == nil || *got != previous {
		t.Fatalf("failed pending camera dependency changed SQLite: %#v, %v; want %#v", got, err, previous)
	}
	if got, err := serviceAPI.GetViewport(targetPath); err != nil || got != nil {
		t.Fatalf("blocked navigation touched target repository camera: %#v, %v", got, err)
	}
}
