package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

func TestNativeAppearanceUpdatesAndRestoresOnReopen(t *testing.T) {
	isolateConfigDir(t)
	workspace, _ := loadPaletteWorkspace(t, "Appearance", []paletteWorkspaceAsset{{name: "settings.png"}})
	desktop := NewDesktop(nil)
	desktop.workspace, desktop.page, desktop.generation = workspace, assetsPage, 1
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	var dark bool
	var spacing float32
	tester := ui.NewTester(func(c *ui.Context) {
		desktop.View(c)
		dark, spacing = c.Theme().Dark, c.Theme().Space(1)
	}, 1000, 700)
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)

	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		tester.Frame()
	}
	openSelect := func(label string) {
		t.Helper()
		node, ok := tester.AccessByRole(ui.RolePopUpButton, label)
		if !ok || node.Disabled {
			t.Fatalf("unavailable selector %q: %+v", label, node)
		}
		tester.ClickAt(node.Bounds.X+node.Bounds.W/2, node.Bounds.Y+node.Bounds.H/2)
		tester.Frame()
	}
	openSelect("Theme")
	click("Dark")
	if !dark {
		t.Fatal("selecting Dark did not update the mounted theme")
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingTheme)
	openSelect("Density")
	click("Compact")
	if spacing != 3 {
		t.Fatalf("compact spacing = %g, want 3", spacing)
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingDensity)

	if got, err := repoconfig.LoadAppearance(); err != nil || got != (repoconfig.Appearance{Theme: "dark", Density: "compact"}) {
		t.Fatalf("saved appearance = %+v, %v", got, err)
	}
	if desktop.workspace != workspace || desktop.generation != 1 || desktop.paletteRescanPending {
		t.Fatal("appearance changed the active workspace")
	}

	reopened := NewDesktop(nil)
	reopenedTester := ui.NewTester(func(c *ui.Context) {
		reopened.View(c)
		dark, spacing = c.Theme().Dark, c.Theme().Space(1)
	}, 1000, 700)
	reopenedTester.Frame()
	if !dark || spacing != 3 {
		t.Fatalf("reopened dark = %t, spacing = %g; want dark and compact", dark, spacing)
	}
}
