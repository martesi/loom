package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestChangeCameraPersistsThroughExistingViewportSetting(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "camera repository")
	repo := bootstrapCameraTestRepo(t, repositoryPath)
	repositoryPath = repo.Path
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.workspace = &WorkspaceData{
		Repository: repoapp.Repository{Path: repositoryPath},
		Viewport:   service.Viewport{Zoom: 1},
	}

	want := service.Viewport{X: 123.5, Y: -48.25, Zoom: 1.75}
	desktop.changeCamera(want)

	got, err := (&service.ImageService{}).GetViewport(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != want {
		t.Fatalf("saved viewport = %#v, want %#v", got, want)
	}
}

func TestCameraSavesStayBoundToRepositoryAcrossAtoBtoA(t *testing.T) {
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
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	commands := make(chan repositoryCommand, 3)
	serviceExecute := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == setCameraCommand {
			commands <- command
		}
		return serviceExecute(command)
	})
	open := func(path string) {
		desktop.openRepository(path)
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
	}
	save := func(viewport service.Viewport) repositoryCommand {
		desktop.changeCamera(viewport)
		desktop.stateMu.Lock()
		id := desktop.cameraCommandID
		desktop.stateMu.Unlock()
		awaitCommand(t, desktop.owner, id)
		awaitUpdate(t, dispatcher)()
		return <-commands
	}

	open(firstPath)
	firstView := service.Viewport{X: 31, Y: -27, Zoom: 1.35}
	firstCommand := save(firstView)
	open(secondPath)
	secondView := service.Viewport{X: -90, Y: 42, Zoom: 0.8}
	secondCommand := save(secondView)
	open(firstPath)
	if desktop.workspace == nil || desktop.workspace.Viewport != firstView {
		t.Fatalf("A→B→A did not restore first camera before new input: %#v", desktop.workspace)
	}
	reopenedView := service.Viewport{X: -11, Y: 76, Zoom: 1.1}
	thirdCommand := save(reopenedView)
	if firstCommand.session == thirdCommand.session || secondCommand.session == thirdCommand.session ||
		!cameraTestPathsSameFile(firstPath, firstCommand.targetPath) ||
		!cameraTestPathsSameFile(secondPath, secondCommand.targetPath) ||
		!cameraTestPathsSameFile(firstPath, thirdCommand.targetPath) || cameraTestPathsSameFile(firstPath, secondPath) {
		t.Fatalf("camera command identities lost repository session binding: A1=%#v B=%#v A2=%#v; A1 %s; B %s; A2 %s",
			firstCommand, secondCommand, thirdCommand,
			cameraTestPathDetails(firstPath, firstCommand.targetPath),
			cameraTestPathDetails(secondPath, secondCommand.targetPath),
			cameraTestPathDetails(firstPath, thirdCommand.targetPath))
	}
	if desktop.workspace == nil || desktop.workspace.Viewport != reopenedView || !desktop.workspace.ViewportSaved {
		t.Fatalf("A→B→A reopened wrong camera state: %#v", desktop.workspace)
	}
	for path, want := range map[string]service.Viewport{firstPath: reopenedView, secondPath: secondView} {
		got, err := (&service.ImageService{}).GetViewport(path)
		if err != nil || got == nil || *got != want {
			t.Fatalf("repository %q camera = %#v, %v; want %#v", path, got, err, want)
		}
	}
}
