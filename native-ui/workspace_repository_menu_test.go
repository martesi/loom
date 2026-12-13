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
	}), float32(640), float32(240))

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
	maliciousCurrentCollision := repoapp.Repository{Name: "Project", Path: "/private/other-current"}
	long := repoapp.Repository{Name: strings.Repeat("x", repositoryMenuLabelLimit), Path: "/private/long"}
	choices := []repoapp.Repository{maliciousCurrentCollision, long}
	labels := repositoryMenuLabels(current, choices)
	reserved := map[string]bool{
		truncateRepositoryLabel(repositoryDisplayName(current), repositoryMenuLabelLimit): true,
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

func TestNativeCanvasRepositorySwitcherFollowsWindowResize(t *testing.T) {
	_, _, tester, _ := openCanvasPointerFixture(t)
	for _, tc := range []struct {
		width    float32
		min, max float32
	}{
		{width: 1200, min: 207, max: 209},
		{width: 360, min: 80, max: 125},
		{width: 1200, min: 207, max: 209},
	} {
		tester.Resize(tc.width, 640)
		tester.Frame()
		switcher, ok := tester.AccessNamed("Switch repository")
		if !ok || switcher.Bounds.W < tc.min || switcher.Bounds.W > tc.max {
			t.Fatalf("repository switcher at %.0f px: %+v; expected %.0f–%.0f px width", tc.width, switcher.Bounds, tc.min, tc.max)
		}
		lastRight := switcher.Bounds.X + switcher.Bounds.W
		for _, label := range []string{"View", "Edit", "Show commands", "Assets", "Inspector", "Repository actions"} {
			control, ok := tester.AccessNamed(label)
			if !ok || control.Bounds.W <= 0 || control.Bounds.X < lastRight-1 || control.Bounds.X+control.Bounds.W > tc.width-12 {
				t.Fatalf("%s is clipped or overlaps its neighbor at %.0f px: %+v (previous right %.1f)", label, tc.width, control.Bounds, lastRight)
			}
			lastRight = control.Bounds.X + control.Bounds.W
		}
		if tc.width == 360 {
			if err := tester.Click("Repository actions"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Settings…"); !ok {
				t.Fatal("Repository actions did not open in the narrow Canvas toolbar")
			}
			tester.Key(0, ui.KeyEscape)
			if !tester.Focused("Repository actions") {
				t.Fatal("Escape did not return focus to Repository actions")
			}
		}
	}
}
