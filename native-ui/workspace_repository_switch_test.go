package nativeui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
	"loom/internal/store"
)

func TestWorkspaceHeaderSwitchesSQLiteRepositoriesWithoutLeakingSelection(t *testing.T) {
	isolateConfigDir(t)
	firstPath := filepath.Join(t.TempDir(), "Shared Project")
	secondPath := filepath.Join(t.TempDir(), "Shared Project")
	first := seedRepositoryWithOneImage(t, firstPath)
	second := seedRepositoryWithOneImage(t, secondPath)

	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, 1000, 700)
	firstRecentRow := fmt.Sprintf("%s, %s, 1 image, Opened just now", first.Name, first.Path)
	if err := tester.Click(firstRecentRow); err != nil {
		t.Fatalf("open first repository from Recent: %v; rows=%q", err, tester.Texts())
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || len(desktop.workspace.Assets) != 1 || desktop.workspace.Assets[0].ID != 1 {
		t.Fatalf("first SQLite workspace = %#v", desktop.workspace)
	}
	desktop.switchRecentRepository(first.Path)
	if desktop.loading || desktop.activeID != 0 || desktop.workspace.Repository.Path != first.Path {
		t.Fatalf("switching to the current path was not a no-op: loading=%v active=%d workspace=%q", desktop.loading, desktop.activeID, desktop.workspace.Repository.Path)
	}
	if err := tester.Click("portrait.png · 1"); err != nil {
		t.Fatalf("select first repository asset: %v", err)
	}
	if err := tester.Click("Canvas"); err != nil {
		t.Fatalf("change first workspace page: %v", err)
	}
	if desktop.selectedID != 1 || desktop.page != canvasPage {
		t.Fatalf("pre-switch state: selection=%d page=%d", desktop.selectedID, desktop.page)
	}

	switchFromHeader := func(wantPath string) {
		t.Helper()
		if err := tester.Click("Switch repository"); err != nil {
			t.Fatalf("open workspace repository switcher: %v", err)
		}
		var target string
		for _, access := range tester.AccessAll() {
			if access.Role == ui.RoleMenuItem && strings.Contains(access.Name, "Shared Project") && !strings.Contains(access.Name, "Current") {
				target = access.Name
				break
			}
		}
		if target == "" {
			t.Fatalf("workspace switcher has no alternative; accessibility=%#v", tester.AccessAll())
		}
		if err := tester.Click(target); err != nil {
			t.Fatalf("select repository menu item %q: %v", target, err)
		}
		awaitDesktopLoad(t, desktop, dispatcher)
		tester.Frame()
		if desktop.workspace == nil || desktop.workspace.Repository.Path != wantPath {
			t.Fatalf("active repository = %#v, want path %q", desktop.workspace, wantPath)
		}
		if len(desktop.workspace.Assets) != 1 || desktop.workspace.Assets[0].ID != 1 {
			t.Fatalf("switched SQLite asset IDs = %#v, want the independent fixture's ID 1", desktop.workspace.Assets)
		}
		if desktop.selectedID != 0 || desktop.page != assetsPage {
			t.Fatalf("repository switch leaked prior view state: selection=%d page=%d", desktop.selectedID, desktop.page)
		}
		identity, _, requested, closed := desktop.preview.current()
		if identity.repository != wantPath || identity.imageID != 0 || requested || closed {
			t.Fatalf("preview owner after switch = identity=%#v requested=%v closed=%v", identity, requested, closed)
		}
	}
	switchFromHeader(second.Path)
	switchFromHeader(first.Path)
}

func TestWorkspaceHeaderSwitchFailureRetainsCurrentWorkspaceAndSelection(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Working Project"))
	badPath := filepath.Join(t.TempDir(), "no longer a repository")
	if err := os.WriteFile(badPath, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(first.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.recent = append(desktop.recent, repoapp.Repository{ID: "stale-id", Name: "Stale Project", Path: badPath})
	desktop.selectAsset(1)
	desktop.page = canvasPage
	tester := ui.NewTester(desktop.View, 1000, 700)
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open workspace repository switcher: %v", err)
	}
	if err := tester.Click("Stale Project"); err != nil {
		t.Fatalf("select stale repository entry: %v", err)
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != first.Path || desktop.selectedID != 1 || desktop.page != canvasPage {
		t.Fatalf("failed switch replaced current workspace state: workspace=%#v selection=%d page=%d", desktop.workspace, desktop.selectedID, desktop.page)
	}
	identity, _, _, _ := desktop.preview.current()
	if identity.repository != first.Path || identity.imageID != 1 {
		t.Fatalf("failed switch did not restore the current preview identity: %#v", identity)
	}
	if !strings.Contains(desktop.errorText, "open repo at") || !tester.HasText("Workspace error:") {
		t.Fatalf("failed switch error was not shown: state=%q text=%q", desktop.errorText, tester.Texts())
	}
}

func TestWorkspaceHeaderSwitchQueueRejectionRetainsCurrentWorkspaceAndPreview(t *testing.T) {
	isolateConfigDir(t)
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Current Project"))
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Other Project"))
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.openRepository(first.Path)
	awaitDesktopLoad(t, desktop, dispatcher)
	desktop.selectAsset(1)
	desktop.page = canvasPage
	tester := ui.NewTester(desktop.View, 1000, 700)
	awaitShutdown(t, desktop.owner, "switch queue rejection fixture")
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open repository switcher: %v", err)
	}
	if err := tester.Click(second.Name); err != nil {
		t.Fatalf("select alternative after owner shutdown: %v", err)
	}
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != first.Path || desktop.selectedID != 1 || desktop.page != canvasPage {
		t.Fatalf("rejected switch changed current workspace: workspace=%#v selected=%d page=%d", desktop.workspace, desktop.selectedID, desktop.page)
	}
	identity, _, _, closed := desktop.preview.current()
	if identity.repository != first.Path || identity.imageID != 1 || closed {
		t.Fatalf("rejected switch did not restore current preview: identity=%#v closed=%v", identity, closed)
	}
	if !strings.Contains(desktop.errorText, "queue is full or shutting down") || !tester.HasText("Workspace error:") {
		t.Fatalf("queue rejection error not visible: state=%q texts=%q", desktop.errorText, tester.Texts())
	}
}

func TestWorkspaceHeaderOverflowRouteReturnsToRecent(t *testing.T) {
	isolateConfigDir(t)
	recentFixture := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Saved recent"))
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{
		ID: "current", Name: "Current", Path: "/repos/current",
	}, Canvas: &service.CanvasData{}}
	desktop.recent = make([]repoapp.Repository, repositoryMenuLimit+1)
	for i := range desktop.recent {
		desktop.recent[i] = repoapp.Repository{
			ID: "colliding-id", Name: fmt.Sprintf("Repository %02d", i), Path: fmt.Sprintf("/repos/%02d", i),
		}
	}
	desktop.recent = append(desktop.recent, recentFixture)
	tester := ui.NewTester(desktop.View, 900, 600)
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open bounded repository menu: %v", err)
	}
	tester.Key(0, ui.KeyEnd)
	if !tester.Focused("Open all recent repositories…") {
		t.Fatal("overflow route is not reachable by keyboard")
	}
	tester.Key(0, ui.KeyEnter)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace != nil || desktop.loading || !tester.HasText("RECENT") {
		t.Fatalf("overflow route did not return to Recent: workspace=%#v loading=%v texts=%q", desktop.workspace, desktop.loading, tester.Texts())
	}
}

func TestWorkspaceHeaderDisablesRepositorySwitchWhileLoadingOrClosed(t *testing.T) {
	isolateConfigDir(t)
	for _, state := range []struct {
		name    string
		loading bool
		closed  bool
		attach  bool
	}{
		{name: "loading", loading: true, attach: true},
		{name: "closed", closed: true, attach: true},
		{name: "missing owner", attach: false},
	} {
		t.Run(state.name, func(t *testing.T) {
			desktop := NewDesktop(nil)
			if state.attach {
				desktop.attachDispatcher(newQueuedDispatcher())
				t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
			}
			desktop.workspace = &WorkspaceData{Repository: repoapp.Repository{
				ID: "current", Name: "Current", Path: "/repos/current",
			}}
			desktop.recent = []repoapp.Repository{{ID: "other", Name: "Other", Path: "/repos/other"}}
			desktop.loading = state.loading
			if state.closed {
				desktop.Close()
				awaitShutdown(t, desktop.owner, "closed workspace header fixture")
			}
			tester := ui.NewTester(desktop.View, 800, 500)
			button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
			if !ok || !button.Disabled || button.Expanded {
				t.Fatalf("switch control in %s state = %#v, found %v", state.name, button, ok)
			}
		})
	}
}

func seedRepositoryWithOneImage(t *testing.T, path string) repoapp.Repository {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(path, "portrait.png"), color.RGBA{R: 190, G: 90, B: 60, A: 255})
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].ID != 1 {
		_ = repository.Close()
		t.Fatalf("seeded image rows = %#v, want one row with ID 1", images)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := repoapp.New(nil).Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return *opened
}

func awaitDesktopLoad(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher) {
	t.Helper()
	for desktop.loading {
		awaitUpdate(t, dispatcher)()
	}
}
