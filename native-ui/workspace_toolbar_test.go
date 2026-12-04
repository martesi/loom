package nativeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

func TestWorkspaceToolbarRoutesSupportedActionsAndReportsState(t *testing.T) {
	var mode string
	var commands, assets, inspector, focus int
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository:    repoapp.Repository{Name: "Synthetic repository", Path: "/tmp/synthetic repository"},
		ShortcutHints: map[string]string{"show-commands": "Ctrl+K", "toggle-assets": "Ctrl+1"},
		Mode:          string(workspaceToolbarEdit),
		Ready:         true,
		AssetsOpen:    true,
		InspectorOpen: false,
	}, WorkspaceToolbarActions{
		ChangeMode:         func(value string) { mode = value },
		OpenCommandPalette: func() { commands++ },
		ToggleAssets:       func() { assets++ },
		ToggleInspector:    func() { inspector++ },
		ToggleFocusCanvas:  func() { focus++ },
	}), 900, 180)

	for _, label := range []string{
		"Synthetic repository", "/tmp/synthetic repository", "View", "Edit",
		"Show commands", "Assets", "Inspector", "Repository actions", "Switch repository", "Focus Canvas",
	} {
		if !tester.HasText(label) {
			t.Errorf("toolbar is missing %q: %q", label, tester.Texts())
		}
	}
	edit, ok := tester.AccessByRole(ui.RoleToggleButton, "Edit")
	if !ok || !edit.Checked || edit.Disabled {
		t.Fatalf("edit toggle accessibility state = %#v, found %v", edit, ok)
	}
	assetsState, ok := tester.AccessByRole(ui.RoleToggleButton, "Assets")
	if !ok || !assetsState.Checked || assetsState.Disabled {
		t.Fatalf("assets toggle accessibility state = %#v, found %v", assetsState, ok)
	}
	if state, ok := tester.Access("Show commands"); !ok || state.Description != "Open the command palette · Ctrl+K" {
		t.Fatalf("command shortcut description = %#v, found %v", state, ok)
	}
	if _, ok := tester.AccessByRole(ui.RoleToolbar, "Canvas workspace controls"); !ok {
		t.Fatal("toolbar is missing its accessible role and name")
	}

	if err := tester.Click("View"); err != nil {
		t.Fatalf("choose View mode: %v", err)
	}
	if mode != string(workspaceToolbarView) {
		t.Fatalf("mode callback value = %q, want view", mode)
	}
	for _, name := range []string{"Show commands", "Assets", "Inspector", "Focus Canvas"} {
		if err := tester.Click(name); err != nil {
			t.Fatalf("activate %s: %v", name, err)
		}
	}
	if commands != 1 || assets != 1 || inspector != 1 || focus != 1 {
		t.Fatalf("callback counts: commands=%d assets=%d inspector=%d focus=%d", commands, assets, inspector, focus)
	}
}

func TestWorkspaceToolbarReadinessAndMissingCallbacksDisableControls(t *testing.T) {
	modeChanges := 0
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository: repoapp.Repository{Name: "Not ready"},
		Mode:       string(workspaceToolbarView),
		Ready:      false,
	}, WorkspaceToolbarActions{
		ChangeMode:   func(string) { modeChanges++ },
		OpenSettings: func() {},
	}), 800, 160)
	for _, label := range []string{"View", "Edit"} {
		state, ok := tester.Access(label)
		if !ok || !state.Disabled {
			t.Errorf("%q disabled state = %#v, found %v", label, state, ok)
		}
	}
	_ = tester.Click("Edit")
	if modeChanges != 0 {
		t.Fatalf("disabled mode button invoked callback %d times", modeChanges)
	}
	for _, label := range []string{"Show commands", "Assets", "Inspector", "Focus Canvas", "Switch repository"} {
		state, ok := tester.Access(label)
		if !ok || !state.Disabled {
			t.Errorf("missing callback control %q disabled state = %#v, found %v", label, state, ok)
		}
	}
	if err := tester.Click("Repository actions"); err != nil {
		t.Fatalf("open available repository action: %v", err)
	}
	for _, label := range []string{"Prompt library…", "Import media"} {
		state, ok := tester.Access(label)
		if !ok || !state.Disabled {
			t.Errorf("missing menu callback %q disabled state = %#v, found %v", label, state, ok)
		}
	}
}

func TestWorkspaceToolbarFocusCanvasAndKeyboardAccessibility(t *testing.T) {
	var exits int
	focused := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository:    repoapp.Repository{Name: "Focus fixture"},
		FocusCanvas:   true,
		ShortcutHints: map[string]string{"toggle-focus-canvas": "Shift+F"},
	}, WorkspaceToolbarActions{ToggleFocusCanvas: func() { exits++ }}), 360, 120)
	if !focused.HasText("Exit Focus Canvas") || focused.HasText("Show commands") || focused.HasText("Assets") {
		t.Fatalf("focus state controls = %q", focused.Texts())
	}
	focused.Key(0, ui.KeyTab)
	if !focused.Focused("Exit Focus Canvas") {
		t.Fatal("Tab did not focus the focus-mode exit control")
	}
	exit, ok := focused.Access("Exit Focus Canvas")
	if !ok || !strings.Contains(exit.Description, "Shift+F") {
		t.Fatalf("focus-exit shortcut description = %#v, found %v", exit, ok)
	}
	if exit.Bounds.X > 4 || exit.Bounds.Y < 40 || exit.Bounds.Y > 60 {
		t.Fatalf("focus exit is not placed at the left-center edge: %#v", exit.Bounds)
	}
	focused.Key(0, ui.KeyEnter)
	if exits != 1 {
		t.Fatalf("keyboard exit callback calls = %d, want 1", exits)
	}

	keyboard := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository: repoapp.Repository{Name: "Keyboard fixture"},
		Mode:       string(workspaceToolbarView),
		Ready:      true,
	}, WorkspaceToolbarActions{
		ChangeMode: func(string) {},
	}), 320, 220)
	keyboard.Key(0, ui.KeyTab)
	if !keyboard.Focused("Repository actions") && !keyboard.Focused("Switch repository") && !keyboard.Focused("View") && !keyboard.Focused("Edit") {
		t.Fatal("Tab did not focus a toolbar control")
	}
	for _, label := range []string{"View", "Edit", "Show commands", "Assets", "Inspector", "Focus Canvas", "Switch repository", "Repository actions"} {
		access, ok := keyboard.Access(label)
		if !ok {
			t.Errorf("narrow toolbar has no accessible control %q", label)
			continue
		}
		if access.Bounds.X < 0 || access.Bounds.Y < 0 || access.Bounds.X+access.Bounds.W > 320 || access.Bounds.Y+access.Bounds.H > 220 {
			t.Errorf("narrow control %q bounds are outside the window: %#v", label, access.Bounds)
		}
	}
	assertRenderedText(t, keyboard.Image(), mustFind(t, keyboard, "View"))
	writeScreenshot(t, "workspace-toolbar-narrow", keyboard.Image())
}

func TestWorkspaceToolbarRepositoryMenusSupportKeyboardAndInjectedSelection(t *testing.T) {
	var selected string
	current := repoapp.Repository{ID: "current-id", Name: "Current repo", Path: "/repos/current"}
	data := WorkspaceToolbarData{
		Repository: current,
		Repositories: []repoapp.Repository{
			current,
			{ID: "duplicate-current-path", Name: "Duplicate current path", Path: current.Path},
			{ID: current.ID, Name: "Duplicate current ID", Path: "/repos/stale-current-id"},
			{ID: "other-id", Name: "Other repo", Path: "/repos/other"},
			{ID: "duplicate-path-id", Name: "Duplicate path", Path: "/repos/other"},
			{ID: "other-id", Name: "Duplicate ID", Path: "/repos/stale-other-id"},
		},
	}
	actions := WorkspaceToolbarActions{
		SelectRepository: func(path string) { selected = path },
	}
	selection := ui.NewTester(WorkspaceToolbar(data, actions), 320, 220)
	switchButton, ok := selection.AccessByRole(ui.RoleMenuButton, "Switch repository")
	if !ok || switchButton.Disabled {
		t.Fatalf("one distinct other repository should enable switching: %#v, found %v", switchButton, ok)
	}
	selection.Key(0, ui.KeyTab)
	if !selection.Focused("Switch repository") {
		t.Fatal("Tab did not focus Switch repository")
	}
	selection.Key(0, ui.KeyEnter)
	if state, ok := selection.Access("Current repo · Current"); !ok || !state.Disabled {
		t.Fatalf("current repository menu entry = %#v, found %v", state, ok)
	}
	for _, duplicate := range []string{"Duplicate current path", "Duplicate path"} {
		if _, ok := selection.Access(duplicate); ok {
			t.Errorf("duplicate repository path %q was shown", duplicate)
		}
	}
	if _, ok := selection.Access("Duplicate current ID"); !ok {
		t.Fatal("distinct repository path was dropped because its ID collided")
	}
	if _, ok := selection.Access("Duplicate ID"); !ok {
		t.Fatal("distinct repository path was dropped because its ID collided")
	}
	selection.Key(0, ui.KeyDown)
	other, ok := selection.Access("Other repo")
	if !ok || other.Bounds.X < 0 || other.Bounds.Y < 0 || other.Bounds.X+other.Bounds.W > 320 || other.Bounds.Y+other.Bounds.H > 220 {
		t.Fatalf("repository menu item is missing or clipped at 320×220: %#v, found %v", other, ok)
	}
	if !selection.Focused("Other repo") {
		t.Fatal("repository menu did not move focus to the available repository")
	}
	selection.Key(0, ui.KeyEnter)
	if selected != "/repos/other" {
		t.Fatalf("selected repository path = %q", selected)
	}

	var pointerSelected string
	pointerActions := actions
	pointerActions.SelectRepository = func(path string) { pointerSelected = path }
	pointer := ui.NewTester(WorkspaceToolbar(data, pointerActions), 320, 220)
	if err := pointer.Click("Switch repository"); err != nil {
		t.Fatalf("open repository menu by pointer: %v", err)
	}
	if err := pointer.Click("Other repo"); err != nil {
		t.Fatalf("select repository by pointer: %v", err)
	}
	if pointerSelected != "/repos/other" {
		t.Fatalf("pointer-selected repository path = %q", pointerSelected)
	}

	var settings, prompts, imports int
	menu := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository: repoapp.Repository{Name: "Menu fixture"},
	}, WorkspaceToolbarActions{
		OpenSettings:      func() { settings++ },
		OpenPromptLibrary: func() { prompts++ },
		ImportMedia:       func() { imports++ },
	}), 700, 180)
	menu.Key(0, ui.KeyTab)
	if !menu.Focused("Repository actions") {
		t.Fatal("Tab did not focus Repository actions")
	}
	menu.Key(0, ui.KeyEnter)
	if !menu.Focused("Settings…") {
		t.Fatal("Enter did not open the repository menu on its first item")
	}
	menu.Key(0, ui.KeyDown)
	if !menu.Focused("Prompt library…") {
		t.Fatal("Down did not move focus to Prompt library")
	}
	menu.Key(0, ui.KeyEnter)
	if prompts != 1 || settings != 0 {
		t.Fatalf("keyboard repository action callbacks: settings=%d prompts=%d", settings, prompts)
	}
	menu.Key(0, ui.KeyEnter)
	menu.Key(0, ui.KeyEnd)
	if !menu.Focused("Import media") {
		t.Fatal("End did not focus Import media")
	}
	menu.Key(0, ui.KeyEnter)
	if imports != 1 {
		t.Fatalf("keyboard import callback calls = %d, want 1", imports)
	}
}

func TestWorkspaceToolbarSwitchPreservesDistinctPathsAndDisambiguatesNames(t *testing.T) {
	current := repoapp.Repository{ID: "shared-id", Name: "Current", Path: "/repos/current"}
	first := repoapp.Repository{ID: "shared-id", Name: "Same name", Path: "/teams/one/project"}
	second := repoapp.Repository{ID: "shared-id", Name: "Same name", Path: "/teams/two/project"}
	var selected string
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository:   current,
		Repositories: []repoapp.Repository{current, first, second},
	}, WorkspaceToolbarActions{
		SelectRepository: func(path string) { selected = path },
	}), 640, 240)

	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open switch menu: %v", err)
	}
	var labels []string
	for _, access := range tester.AccessAll() {
		if strings.Contains(access.Name, "Same name") {
			labels = append(labels, access.Name)
		}
	}
	if len(labels) != 2 || labels[0] == labels[1] {
		t.Fatalf("same-name repositories have ambiguous menu labels: %q", labels)
	}
	if !strings.Contains(labels[0], "one") || !strings.Contains(labels[1], "two") {
		t.Fatalf("same-name repository labels do not expose their distinct parent paths: %q", labels)
	}
	if err := tester.Click(labels[1]); err != nil {
		t.Fatalf("select second same-name repository: %v", err)
	}
	if selected != second.Path {
		t.Fatalf("selected path = %q, want %q", selected, second.Path)
	}
}

func TestWorkspaceToolbarSwitchLabelsReserveCurrentAndOverflowActions(t *testing.T) {
	current := repoapp.Repository{Name: "Project", Path: "/private/current"}
	maliciousCurrentCollision := repoapp.Repository{Name: "Project · Current", Path: "/private/other-current"}
	maliciousOverflowCollision := repoapp.Repository{Name: repositoryMenuRecentLabel, Path: "/private/overflow"}
	long := repoapp.Repository{Name: strings.Repeat("x", repositoryMenuLabelLimit), Path: "/private/long"}
	choices := []repoapp.Repository{maliciousCurrentCollision, maliciousOverflowCollision, long}
	labels := repositoryMenuLabels(current, choices, true)
	reserved := map[string]bool{
		truncateRepositoryLabel(repositoryDisplayName(current)+" · Current", repositoryMenuLabelLimit): true,
		repositoryMenuRecentLabel: true,
	}
	seen := make(map[string]bool)
	for _, label := range labels {
		if reserved[label] || seen[label] {
			t.Errorf("repository label collides with a reserved action or duplicate: %q", label)
		}
		if len([]rune(label)) > repositoryMenuLabelLimit {
			t.Errorf("disambiguated label exceeds %d runes: %d", repositoryMenuLabelLimit, len([]rune(label)))
		}
		seen[label] = true
	}
	if strings.Contains(labels[1], repositoryMenuRecentLabel) && labels[1] == repositoryMenuRecentLabel {
		t.Fatal("repository label took the Recent action label")
	}
}

func TestWorkspaceToolbarRepositoryMenuBoundsEntriesAndOffersRecentRoute(t *testing.T) {
	current := repoapp.Repository{ID: "current", Name: "Current", Path: "/repos/current"}
	repositories := make([]repoapp.Repository, 0, repositoryMenuLimit+1)
	for i := 0; i <= repositoryMenuLimit; i++ {
		repositories = append(repositories, repoapp.Repository{
			ID: "colliding-id", Name: strings.Repeat("Long repository name ", 20),
			Path: fmt.Sprintf("/repos/repository-%02d", i),
		})
	}
	more := 0
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository: current, Repositories: repositories,
	}, WorkspaceToolbarActions{
		SelectRepository:       func(string) {},
		OpenRecentRepositories: func() { more++ },
	}), 640, 300)
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open switch menu: %v", err)
	}
	visible := 0
	for _, access := range tester.AccessAll() {
		if strings.Contains(access.Name, "Long repository name") {
			visible++
			if len([]rune(access.Name)) > repositoryMenuLabelLimit {
				t.Errorf("menu label exceeds %d runes: %d", repositoryMenuLabelLimit, len([]rune(access.Name)))
			}
		}
	}
	if visible != repositoryMenuLimit {
		t.Fatalf("rendered %d repository choices, want bounded %d", visible, repositoryMenuLimit)
	}
	if _, ok := tester.Access("Open all recent repositories…"); !ok {
		t.Fatal("truncated repository menu does not offer a route to Recent")
	}
	tester.Key(0, ui.KeyEnd)
	if !tester.Focused("Open all recent repositories…") {
		t.Fatal("keyboard could not reach the full Recent route after truncation")
	}
	tester.Key(0, ui.KeyEnter)
	if more != 1 {
		t.Fatalf("Recent route callback calls = %d, want 1", more)
	}
}

func TestRepositoryMenuChoiceScanStopsAtBoundAndOffersRecentRoute(t *testing.T) {
	current := repoapp.Repository{Path: "/repos/current"}
	repositories := make([]repoapp.Repository, repositoryMenuScanLimit+8)
	repositories[0] = repoapp.Repository{Name: "Visible alternative", Path: "/repos/visible"}
	for i := 1; i < repositoryMenuScanLimit; i++ {
		repositories[i] = repoapp.Repository{Name: "Duplicate path", Path: "/repos/visible"}
	}
	for i := repositoryMenuScanLimit; i < len(repositories); i++ {
		repositories[i] = repoapp.Repository{Name: "Beyond scan bound", Path: fmt.Sprintf("/repos/beyond-%d", i)}
	}

	choices, hasMore := repositoryMenuChoices(current, repositories)
	if len(choices) != 1 || choices[0].Path != "/repos/visible" || !hasMore {
		t.Fatalf("bounded repository choices = %#v, hasMore=%v; want one visible choice and Recent route", choices, hasMore)
	}

	duplicates := make([]repoapp.Repository, repositoryMenuScanLimit+1)
	for i := range duplicates {
		duplicates[i] = current
	}
	duplicates[len(duplicates)-1] = repoapp.Repository{Name: "Beyond scan bound", Path: "/repos/beyond"}
	recentCalls := 0
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository: current, Repositories: duplicates,
	}, WorkspaceToolbarActions{
		OpenRecentRepositories: func() { recentCalls++ },
	}), 640, 240)
	button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
	if !ok || button.Disabled {
		t.Fatalf("unseen repository overflow is not reachable: %#v, found %v", button, ok)
	}
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open overflow-only repository menu: %v", err)
	}
	if _, ok := tester.Access("Open all recent repositories…"); !ok {
		t.Fatal("overflow-only menu does not expose Recent route")
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	if recentCalls != 1 {
		t.Fatalf("overflow-only Recent route calls = %d, want 1", recentCalls)
	}
}

func TestWorkspaceToolbarRepositoryMenusDismissAndDoNotOverlap(t *testing.T) {
	current := repoapp.Repository{ID: "current", Name: "Current repo", Path: "/repos/current"}
	data := WorkspaceToolbarData{
		Repository: current,
		Repositories: []repoapp.Repository{
			current,
			{ID: "other", Name: "Other repo", Path: "/repos/other"},
		},
	}
	newTester := func() *ui.Tester {
		return ui.NewTester(WorkspaceToolbar(data, WorkspaceToolbarActions{
			SelectRepository: func(string) {},
			OpenSettings:     func() {},
		}), 320, 220)
	}

	escape := newTester()
	if err := escape.Click("Switch repository"); err != nil {
		t.Fatalf("open menu for Escape dismissal: %v", err)
	}
	escape.Key(0, ui.KeyEscape)
	if _, ok := escape.Access("Other repo"); ok {
		t.Fatal("Escape left the repository menu open")
	}
	if button, ok := escape.AccessByRole(ui.RoleMenuButton, "Switch repository"); !ok || button.Expanded {
		t.Fatalf("repository switch button remained expanded after Escape: %#v, found %v", button, ok)
	}
	if !escape.Focused("Switch repository") {
		t.Fatal("Escape dismissal did not restore focus to the switch button")
	}

	outside := newTester()
	if err := outside.Click("Switch repository"); err != nil {
		t.Fatalf("open menu for outside-click dismissal: %v", err)
	}
	outside.ClickAt(318, 218)
	if _, ok := outside.Access("Other repo"); ok {
		t.Fatal("outside click left the repository menu open")
	}

	swap := newTester()
	if err := swap.Click("Switch repository"); err != nil {
		t.Fatalf("open repository selector: %v", err)
	}
	if err := swap.Click("Repository actions"); err != nil {
		t.Fatalf("activate another menu while repository selector is open: %v", err)
	}
	if _, ok := swap.Access("Other repo"); ok {
		t.Fatal("repository selector remained open beside repository actions")
	}
	if _, ok := swap.Access("Settings…"); !ok {
		t.Fatal("one click on Repository actions did not open its menu while Switch repository was open")
	}
	if _, ok := swap.Access("Settings…"); !ok {
		t.Fatal("repository actions menu did not open after selector dismissal")
	}
	if button, ok := swap.AccessByRole(ui.RoleMenuButton, "Repository actions"); !ok || !button.Expanded {
		t.Fatalf("repository actions menu button is not expanded: %#v, found %v", button, ok)
	}
}

func TestWorkspaceToolbarPreservesDistinctPathWithCollidingID(t *testing.T) {
	current := repoapp.Repository{ID: "same-id", Name: "Current", Path: "/repos/current"}
	selected := ""
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository: current,
		Repositories: []repoapp.Repository{
			current,
			{ID: current.ID, Name: "Same ID", Path: "/repos/other-path"},
			{ID: "different-id", Name: "Same path", Path: current.Path},
		},
	}, WorkspaceToolbarActions{
		SelectRepository: func(path string) { selected = path },
	}), 320, 220)
	button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
	if !ok || button.Disabled {
		t.Fatalf("distinct path with a colliding ID should enable repository switching: %#v, found %v", button, ok)
	}
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatalf("open switch menu: %v", err)
	}
	if _, ok := tester.Access("Same ID"); !ok {
		t.Fatal("distinct path with colliding ID is absent from the menu")
	}
	if err := tester.Click("Same ID"); err != nil {
		t.Fatalf("choose repository with colliding ID: %v", err)
	}
	if selected != "/repos/other-path" {
		t.Fatalf("selected path = %q, want distinct path", selected)
	}
}

func TestWorkspaceToolbarSwitchAvailabilityUsesDistinctEligibleAlternatives(t *testing.T) {
	current := repoapp.Repository{ID: "current", Name: "Current", Path: "/repos/current"}
	other := repoapp.Repository{ID: "other", Name: "Other", Path: "/repos/other"}

	t.Run("one alternative when current is absent", func(t *testing.T) {
		selected := ""
		tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
			Repository:   current,
			Repositories: []repoapp.Repository{other},
		}, WorkspaceToolbarActions{
			SelectRepository: func(path string) { selected = path },
		}), 320, 220)
		button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
		if !ok || button.Disabled {
			t.Fatalf("one supplied alternative should enable switching: %#v, found %v", button, ok)
		}
		if err := tester.Click("Switch repository"); err != nil {
			t.Fatalf("open one-alternative menu: %v", err)
		}
		if err := tester.Click("Other"); err != nil {
			t.Fatalf("choose one supplied alternative: %v", err)
		}
		if selected != other.Path {
			t.Fatalf("selected path = %q, want %q", selected, other.Path)
		}
	})

	t.Run("eligible alternative without callback", func(t *testing.T) {
		tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
			Repository:   current,
			Repositories: []repoapp.Repository{other},
		}, WorkspaceToolbarActions{}), 320, 220)
		button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
		if !ok || !button.Disabled {
			t.Fatalf("missing callback should disable an eligible alternative: %#v, found %v", button, ok)
		}
	})

	t.Run("empty path is not eligible", func(t *testing.T) {
		tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
			Repository: current,
			Repositories: []repoapp.Repository{
				{Name: "No path"},
				{ID: "no-path-id", Name: "Still no path", Path: ""},
			},
		}, WorkspaceToolbarActions{
			SelectRepository: func(string) {},
		}), 320, 220)
		button, ok := tester.AccessByRole(ui.RoleMenuButton, "Switch repository")
		if !ok || !button.Disabled {
			t.Fatalf("empty paths should not enable switching: %#v, found %v", button, ok)
		}
	})
}

func TestWorkspaceToolbarLongRepositoryMenuScrollsAndKeepsSelectionReachable(t *testing.T) {
	current := repoapp.Repository{ID: "current", Name: "Current repository with a long visible label", Path: "/repositories/current"}
	repositories := make([]repoapp.Repository, 0, 25)
	for i := 0; i < 24; i++ {
		repositories = append(repositories, repoapp.Repository{
			ID:   fmt.Sprintf("repo-%02d", i),
			Name: fmt.Sprintf("Alternative repository %02d with a long menu label", i),
			Path: fmt.Sprintf("/repositories/alternative-%02d", i),
		})
	}
	target := repositories[len(repositories)-1]
	selected := ""
	tester := ui.NewTester(WorkspaceToolbar(WorkspaceToolbarData{
		Repository:   current,
		Repositories: repositories,
	}, WorkspaceToolbarActions{
		SelectRepository: func(path string) { selected = path },
	}), 320, 220)
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Switch repository") {
		t.Fatal("Tab did not focus Switch repository in narrow layout")
	}
	tester.Key(0, ui.KeyEnter)
	if _, ok := tester.Access("Alternative repository 00 with a long menu label"); !ok {
		t.Fatal("long repository list did not open")
	}
	tester.Key(0, ui.KeyEnd)
	last, ok := tester.Access(target.Name)
	if !ok || last.Offscreen || last.Bounds.X < 0 || last.Bounds.Y < 0 || last.Bounds.X+last.Bounds.W > 320 || last.Bounds.Y+last.Bounds.H > 220 {
		t.Fatalf("last long menu item is not reachable within 320×220: %#v, found %v", last, ok)
	}
	if !tester.Focused(target.Name) {
		t.Fatal("End did not move focus to the last repository choice")
	}
	writeScreenshot(t, "workspace-toolbar-long-repository-menu", tester.Image())
	tester.Key(0, ui.KeyEnter)
	if selected != target.Path {
		t.Fatalf("keyboard-selected repository path = %q, want %q", selected, target.Path)
	}
}
