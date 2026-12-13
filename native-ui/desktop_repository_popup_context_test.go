package nativeui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeRepositorySwitcherShowsCurrentPathAndImportScope(t *testing.T) {
	isolateConfigDir(t)
	alpha := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Alpha"))
	beta := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Beta"))
	desktop, _, tester := openNativeArrangeJourney(t, alpha.Path, 680, 480)
	desktop.repoWindowIsOpen = func(path string) bool { return path == beta.Path }
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		tester.Frame()
	}
	click("Switch repository")
	current, currentOK := tester.AccessByRole(ui.RoleMenuItem, "Alpha")
	open, openOK := tester.AccessByRole(ui.RoleMenuItem, "Beta")
	footer, contextOK := tester.AccessByRole(ui.RoleMenuItem, alpha.Path)
	const hint = "Imports land at the repository root without placing them on the Canvas."
	if !currentOK || !current.Disabled || current.Description != "Current" || !openOK || open.Disabled || open.Description != "Open" ||
		!contextOK || !footer.Disabled || !strings.Contains(footer.Description, alpha.Path) || !strings.Contains(footer.Description, hint) {
		t.Fatalf("switcher metadata missing: current=%+v open=%+v path=%+v", current, open, footer)
	}
	if !tester.HasText(hint) || footer.Bounds.Y <= open.Bounds.Y {
		t.Fatalf("path and import context must follow the choices: %+v / %+v", footer, open)
	}
	hintBounds, hintOK := tester.Find(hint)
	if !hintOK || hintBounds.X > footer.Bounds.X+12 || hintBounds.W < 340 || hintBounds.Y <= footer.Bounds.Y+15 {
		t.Fatalf("import hint must span the full row below the path: footer=%+v hint=%+v", footer.Bounds, hintBounds)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if desktop.workspace.Repository.Path != alpha.Path || desktop.loading || !tester.Focused("Switch repository") {
		t.Fatal("Escape must close the picker and keep the live source repository focused")
	}
}
