package nativeui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestWorkspaceHeaderOpensAnotherWindowWithoutReplacingSource(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Project"))
	sourceID, _ := addRelatedImageFixture(t, first.Path, "source-child.png")
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Target Project"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(first.Path)
	awaitDesktopLoad(t, d, dispatcher)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	clickCanvasAsset(t, tester, d, sourceID, "portrait.png")
	d.pairingFilter = pairingPaired
	source, generation := d.workspace, d.generation
	var requested []string
	for _, result := range []error{nil, errRepositoryWindowClosing} {
		d.openRepositoryWindow = func(path string, _ func()) error {
			requested = append(requested, path)
			return result
		}
		if err := openRecentMenu(tester); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click(second.Name); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		if tester.HasText(repositoryFocusNoticeTitle) {
			t.Fatalf("a first-open or failed request reported existing-window focus: %q", tester.Texts())
		}
		if result != nil {
			assertUnifiedActionFailure(t, d, tester, "Couldn’t open repository window",
				"The repository window is still closing. Try again.")
		}
	}
	d.switchRecentRepository(first.Path)
	if len(requested) != 2 || requested[0] != second.Path || requested[1] != second.Path {
		t.Fatalf("header requests = %q, want only the two requests for %s", requested, second.Path)
	}
	if d.workspace != source || d.generation != generation || d.loading || d.selectedID != sourceID ||
		d.page != canvasPage || d.pairingFilter != pairingPaired {
		t.Fatalf("source state changed: loading %v; selection %d; page %v; pairing %v",
			d.loading, d.selectedID, d.page, d.pairingFilter)
	}
}

func TestLandingRecentFocusesExistingRepositoryWithoutLoadingIt(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Project"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	tester.Frame()

	requested := make(chan string, 1)
	d.claimRepositoryWindow = func(_ context.Context, path string) (bool, error) {
		requested <- path
		return false, nil // The host already focused the other window.
	}
	d.workspaceLoader = func(context.Context, repoapp.Repository) (*WorkspaceData, error) {
		return nil, errors.New("an already open repository was loaded again")
	}
	for _, repo := range d.recent {
		if repo.Path == first.Path {
			label := fmt.Sprintf("%s, %s, 1 image, %s", repo.Name, repo.Path, repo.OpenedAt)
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	awaitDesktopLoad(t, d, dispatcher)
	select {
	case path := <-requested:
		if path != first.Path {
			t.Fatalf("requested %q, want %q", path, first.Path)
		}
	default:
		t.Fatal("landing selection did not ask the host to claim the existing window")
	}
	if d.workspace != nil || d.errorText != "" {
		t.Fatalf("landing navigated after the host focused an existing window: %s", d.errorText)
	}
}

func TestClosedWindowReservesRepositoryUntilAcceptedCameraSaveDrains(t *testing.T) {
	isolateConfigDir(t)
	path, _ := createZoomJourneyRepository(t)
	serviceAPI := &service.ImageService{}
	old, _, _ := openCameraCloseReopenCanvas(t, path)
	started, release := installHeldZoomSave(t, old)
	defer release()
	first := service.Viewport{X: 20, Y: 3, Zoom: 1.3}
	old.changeCamera(first)
	awaitSignal(t, started, "accepted outgoing camera save")

	// Exercise the real host's close bookkeeping without starting an OS window.
	window := &mygo.Window{}
	host := &desktopWindows{
		open:    map[*mygo.Window]desktopWindow{window: {desktop: old, path: path}},
		closing: make(map[*mygo.Window]desktopWindow),
	}
	host.remove(window)
	if !host.repositoryClosing(path) || host.findRepository(path, nil) != nil {
		t.Fatal("closed window lost its reservation or is still focusable")
	}
	if err := host.openRepository(path, func() { t.Fatal("a closing repository reported focus") }); !errors.Is(err, errRepositoryWindowClosing) {
		t.Fatalf("reopen while an accepted save is pending: %v", err)
	}

	release()
	host.draining.Wait()
	if host.err != nil || host.repositoryClosing(path) {
		t.Fatalf("reservation did not clear after successful drain: %v", host.err)
	}
	fresh, _, _ := openCameraCloseReopenCanvas(t, path)
	if fresh.workspace.Viewport != first {
		t.Fatalf("fresh window missed the accepted write: %+v", fresh.workspace.Viewport)
	}
	final := service.Viewport{X: 50, Y: 4, Zoom: 1.6}
	fresh.changeCamera(final)
	awaitCommand(t, fresh.owner, fresh.cameraCommandID)
	if got := getStoredZoomViewport(t, serviceAPI, path); got != final {
		t.Fatalf("new owner's camera save was not the last write: %+v", got)
	}
}

func TestRecentControllerKeepsClaimWhileSettingsWriteIsPending(t *testing.T) {
	isolateConfigDir(t)
	repo := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Settings Project"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.claimRepositoryWindow = func(context.Context, string) (bool, error) { return true, nil }
	d.openRepository(repo.Path)
	awaitDesktopLoad(t, d, dispatcher)
	d.runOnUI(func() { d.openSettingsOnUI(settingsTabRepository, "") })
	tester := ui.NewTester(d.View, float32(1200), float32(800))
	awaitSettingsLoad(t, d, tester, dispatcher)

	started, hold := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	defer release()
	settings := &service.SettingsService{}
	d.settingsSet = func(path, key, value string) error {
		close(started)
		<-hold
		return settings.Set(path, key, value)
	}
	d.runOnUI(func() { d.saveSettingsValueOnUI(SettingImportMode, settingsImportModeKey, "move") })
	awaitSignal(t, started, "accepted settings write")
	if err := tester.Click("Close settings"); err != nil {
		t.Fatal(err)
	}
	d.backToRecent()
	tester.Frame()
	if d.loading || d.workspace == nil || !tester.HasText("Wait for repository work to finish, then open Recent.") {
		t.Fatal("Recent released the repository while a Settings change was pending")
	}

	release()
	deadline := time.Now().Add(4 * time.Second)
	for d.pendingBackgroundWork() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if d.pendingBackgroundWork() {
		t.Fatal("accepted Settings change did not drain")
	}
	d.backToRecent()
	tester.Frame()
	awaitDesktopLoad(t, d, dispatcher)
	if d.workspace != nil {
		t.Fatal("Recent did not open after the Settings change finished")
	}
	if got, err := settings.Get(repo.Path, settingsImportModeKey); err != nil || got != "move" {
		t.Fatalf("accepted Settings change was not durable: %q, %v", got, err)
	}
}

func TestPaletteRepositorySwitcherPreservesMountedWorkspace(t *testing.T) {
	isolateConfigDir(t)
	source := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Workspace"))
	target := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Target Workspace"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(source.Path)
	awaitDesktopLoad(t, d, dispatcher)
	view := ui.NewTester(d.View, float32(1200), float32(800))
	view.Frame()
	workspace, generation := d.workspace, d.generation
	runWorkspaceCommand(t, d, view, "switch-repository")
	awaitDesktopLoad(t, d, dispatcher)
	view.Frame()
	if d.workspace != workspace || d.generation != generation {
		t.Fatal("switching through the palette unloaded the source repository")
	}
	if err := view.Click("Open Recent"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleMenuItem, target.Name); !ok {
		t.Fatal("palette command did not open the header repository picker")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if button, ok := view.AccessByRole(ui.RoleMenuButton, "Repository actions"); !ok || button.Expanded || !button.Focused {
		t.Fatalf("Escape should close the picker and focus its header button: %#v found=%t", button, ok)
	}
	if d.workspace != workspace || d.generation != generation {
		t.Fatal("closing the repository picker unloaded the source repository")
	}
	view.Key(0, ui.KeyEnter)
	if err := view.Click("Open Recent"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleMenuItem, target.Name); !ok {
		t.Fatal("Enter on the restored trigger did not reopen the repository picker")
	}
}

func TestWorkspaceRepositorySwitcherRefreshesTargets(t *testing.T) {
	isolateConfigDir(t)
	existing := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Existing Workspace"))
	source := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Source Workspace"))
	d := NewDesktop(nil)
	dispatcher := attachPaletteTestDispatcher(t, d)
	d.openRepository(source.Path)
	awaitDesktopLoad(t, d, dispatcher)
	view := ui.NewTester(d.View, float32(1200), float32(800))
	view.Frame()
	target := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "New Other Window"))
	targetWindow := &mygo.Window{}
	host := desktopWindows{open: map[*mygo.Window]desktopWindow{targetWindow: {path: target.Path}}}
	d.repoWindowIsOpen = host.repositoryIsOpen
	focused := 0
	var confirmFocus func()
	d.openRepositoryWindow = func(path string, confirmed func()) error {
		if host.findRepository(path, nil) != targetWindow {
			t.Fatalf("picker requested a repository other than the existing window: %s", path)
		}
		focused++
		confirmFocus = confirmed
		return nil
	}

	workspace, generation := d.workspace, d.generation
	if err := openRecentMenu(view); err != nil {
		t.Fatal(err)
	}
	view.Key(0, ui.KeyHome)
	focusFirstRecentChoice(t, view, source.Name)
	if !view.Focused(existing.Name) {
		t.Fatal("Home did not focus the existing repository")
	}
	for !slices.ContainsFunc(d.recent, func(r repoapp.Repository) bool { return r.Path == target.Path }) {
		awaitUpdate(t, dispatcher)()
		view.Frame()
	}
	if !view.Focused(existing.Name) {
		t.Fatal("refresh did not retain focus on the same repository")
	}
	item, ok := view.AccessByRole(ui.RoleMenuItem, target.Name)
	if !ok || item.Description != "Open" {
		t.Fatalf("recent target is missing or not marked open: %+v, found=%t", item, ok)
	}
	if err := view.Click(target.Name); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if focused != 1 || d.workspace != workspace || d.generation != generation {
		t.Fatalf("picking an already-open target changed the source or did not focus it: focus requests=%d", focused)
	}
	if view.HasText(repositoryFocusNoticeTitle) || confirmFocus == nil {
		t.Fatalf("the source reported focus before the native target reported it: %q", view.Texts())
	}
	confirmFocus()
	view.Frame()
	detail := fmt.Sprintf("Focused the window showing %q.", target.Name)
	if status, ok := view.AccessByRole(ui.RoleStatus, repositoryFocusNoticeTitle); !ok ||
		status.Description != detail || !view.HasText(detail) || !view.Focused("Repository actions") {
		t.Fatalf("the source window did not confirm the successful focus without moving its control focus: %q", view.Texts())
	}
}
