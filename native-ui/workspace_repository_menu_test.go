package nativeui

import (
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

func TestWorkspaceToolbarSwitchLabelsReserveCurrent(t *testing.T) {
	current := repoapp.Repository{Name: "Project", Path: "/private/current"}
	maliciousCurrentCollision := repoapp.Repository{Name: "Project · Current", Path: "/private/other-current"}
	long := repoapp.Repository{Name: strings.Repeat("x", repositoryMenuLabelLimit), Path: "/private/long"}
	choices := []repoapp.Repository{maliciousCurrentCollision, long}
	labels := repositoryMenuLabels(current, choices)
	reserved := map[string]bool{
		truncateRepositoryLabel(repositoryDisplayName(current)+" · Current", repositoryMenuLabelLimit): true,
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
}

func TestRepositoryMenuChoiceScanKeepsLateUniquePaths(t *testing.T) {
	current := repoapp.Repository{Path: "/repos/current"}
	first := repoapp.Repository{Name: "Visible alternative", Path: "/repos/visible"}
	last := repoapp.Repository{Name: "Late alternative", Path: "/repos/late"}
	repositories := make([]repoapp.Repository, 160)
	for i := range repositories {
		repositories[i] = first
	}
	repositories[1], repositories[2] = current, repoapp.Repository{Name: "No path"}
	repositories[len(repositories)-1] = last
	choices := repositoryMenuChoices(current, repositories)
	if len(choices) != 2 || choices[0] != first || choices[1] != last {
		t.Fatalf("menu choices did not preserve order and distinct late paths: %#v", choices)
	}
}
