package nativeui

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestWorkspaceSwitchBackAndCloseRejectLateRepositoryCompletion(t *testing.T) {
	for _, ending := range []string{"back", "close"} {
		t.Run(ending, func(t *testing.T) {
			isolateConfigDir(t)
			first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "First project"))
			second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Second project"))
			desktop := NewDesktop(nil)
			dispatcher := newQueuedDispatcher()
			desktop.attachDispatcher(dispatcher)
			t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			desktop.openRepository(first.Path)
			awaitDesktopLoad(t, desktop, dispatcher)
			tester := ui.NewTester(desktop.View, float32(1000), float32(700))
			tester.Frame()

			started := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			var switchOnce sync.Once
			releaseWork := func() { releaseOnce.Do(func() { close(release) }) }
			originalExecute := desktop.owner.executor()
			desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
				if command.kind == navigateCommand {
					switchOnce.Do(func() {
						close(started)
						<-release
					})
				}
				return originalExecute(command)
			})

			if err := tester.Click("Switch repository"); err != nil {
				t.Fatalf("open switch menu: %v", err)
			}
			if err := tester.Click(second.Name); err != nil {
				t.Fatalf("select second repository: %v", err)
			}
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				releaseWork()
				t.Fatal("repository switch did not enter its command owner")
			}
			if ending == "back" {
				desktop.backToRecent()
			} else {
				desktop.Close()
			}
			releaseWork()
			if ending == "back" {
				awaitDesktopLoad(t, desktop, dispatcher)
				tester.Frame()
				if desktop.workspace != nil || !tester.HasText("RECENT") {
					t.Fatalf("late switch completion replaced Recent: workspace=%#v texts=%q", desktop.workspace, tester.Texts())
				}
			} else {
				awaitShutdown(t, desktop.owner, "closed during repository switch")
				if !desktop.closed || desktop.workspace == nil || desktop.workspace.Repository.Path != first.Path {
					t.Fatalf("late switch completion published after Close: closed=%v workspace=%#v", desktop.closed, desktop.workspace)
				}
			}
		})
	}
}
