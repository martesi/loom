package nativeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
)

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
