package nativeui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
	"loom/internal/service"
)

func TestNativeAppearanceUpdatesAndRestoresOnReopen(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Appearance", []paletteWorkspaceAsset{{name: "settings.png"}})
	if err := (repoconfig.Appearance{Theme: "system", Density: "compact"}).Save(); err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.workspace, desktop.page, desktop.generation = workspace, assetsPage, 1
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	var dark bool
	var spacing float32
	tester := ui.NewTester(func() {
		c := ui.Current()
		desktop.View()
		ui.Effect(func() { dark, spacing = c.Theme().Dark, c.Theme().Space(1) })
	}, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("App"); err != nil {
		t.Fatal(err)
	}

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
		tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
		tester.Frame()
	}
	if spacing != 3 {
		t.Fatalf("saved compact spacing = %g, want 3", spacing)
	}
	openSelect("Theme")
	click("Dark")
	if !dark {
		t.Fatal("selecting Dark did not update the mounted theme")
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingTheme)
	if spacing != 3 {
		t.Fatalf("compact spacing = %g, want 3", spacing)
	}

	if got, err := repoconfig.LoadAppearance(); err != nil || got != (repoconfig.Appearance{Theme: "dark", Density: "compact"}) {
		t.Fatalf("saved appearance = %+v, %v", got, err)
	}
	if desktop.workspace != workspace || desktop.generation != 1 || desktop.paletteRescanPending {
		t.Fatal("appearance changed the active workspace")
	}
	t.Cleanup(func() { service.SetNativePreviewDiskBudgetBytes(service.DefaultNativePreviewDiskBudgetBytes) })
	if err := tester.Focus("Cache limit"); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("1.5")
	tester.Key(0, ui.KeyEnter)
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingPreviewCache)
	if got, err := repoconfig.LoadAppearance(); err != nil || got.PreviewCacheBytes != 1_500_000_000 ||
		got.Theme != "dark" || service.NativePreviewDiskBudgetBytes() != 1_500_000_000 {
		t.Fatalf("saved cache limit = %+v, %v", got, err)
	}

	reopened := NewDesktop(nil)
	if reopened.appearanceState().values.PreviewCacheBytes != 1_500_000_000 {
		t.Fatal("reopened desktop did not restore the cache limit")
	}
	reopenedTester := ui.NewTester(func() {
		c := ui.Current()
		reopened.View()
		ui.Effect(func() { dark, spacing = c.Theme().Dark, c.Theme().Space(1) })
	}, float32(1000), float32(700))
	reopenedTester.Frame()
	if !dark || spacing != 3 {
		t.Fatalf("reopened dark = %t, spacing = %g; want dark and compact", dark, spacing)
	}
}

func TestNativeAppearanceChangesAcrossOpenWindows(t *testing.T) {
	leftWorkspace, _ := loadPaletteWorkspace(t, "Left repository", []paletteWorkspaceAsset{{name: "settings.png"}})
	rightWorkspace, _ := loadPaletteWorkspace(t, "Right repository", []paletteWorkspaceAsset{{name: "settings.png"}})
	if err := (repoconfig.Appearance{Theme: "system", Density: "compact"}).Save(); err != nil {
		t.Fatal(err)
	}
	type viewport struct {
		desktop    *Desktop
		dispatcher *queuedDispatcher
		tester     *ui.Tester
		dark       bool
		spacing    float32
	}
	var windows desktopWindows
	newViewport := func(workspace *WorkspaceData) *viewport {
		d := NewDesktop(nil)
		windows.shareAppearance(d)
		d.workspace, d.page, d.generation = workspace, assetsPage, 1
		v := &viewport{desktop: d, dispatcher: attachPaletteTestDispatcher(t, d)}
		v.tester = ui.NewTester(func() {
			c := ui.Current()
			d.View()
			ui.Effect(func() { v.dark, v.spacing = c.Theme().Dark, c.Theme().Space(1) })
		}, float32(1000), float32(700))
		v.tester.Key(ui.Cmd, ui.KeyComma)
		awaitSettingsLoad(t, d, v.tester, v.dispatcher)
		if err := v.tester.Click("App"); err != nil {
			t.Fatal(err)
		}
		return v
	}
	choose := func(v *viewport, label, option string) {
		t.Helper()
		node, ok := v.tester.AccessByRole(ui.RolePopUpButton, label)
		if !ok || node.Disabled {
			t.Fatalf("unavailable selector %q: %+v", label, node)
		}
		v.tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
		v.tester.Frame()
		if err := v.tester.Click(option); err != nil {
			t.Fatalf("choose %q: %v", option, err)
		}
		v.tester.Frame()
	}
	assertAppearance := func(v *viewport, wantTheme string, dark bool) {
		t.Helper()
		v.tester.Frame()
		theme, themeOK := v.tester.AccessByRole(ui.RolePopUpButton, "Theme")
		if !themeOK || theme.Value != wantTheme || v.dark != dark || v.spacing != 3 {
			t.Fatalf("open window appearance: theme %q dark %t spacing %g", theme.Value, v.dark, v.spacing)
		}
	}
	left, right := newViewport(leftWorkspace), newViewport(rightWorkspace)
	choose(left, "Theme", "Light")
	awaitSettingsSave(t, left.desktop, left.tester, left.dispatcher, SettingTheme)
	choose(right, "Theme", "Dark")
	awaitSettingsSave(t, right.desktop, right.tester, right.dispatcher, SettingTheme)
	if got, err := repoconfig.LoadAppearance(); err != nil || got != (repoconfig.Appearance{Theme: "dark", Density: "compact"}) {
		t.Fatalf("second window must save theme without rewriting legacy density: %+v, %v", got, err)
	}
	assertAppearance(left, "Dark", true)
	assertAppearance(right, "Dark", true)

	// Force a write failure in the isolated config dir without touching
	// the stored settings. Both live windows must roll back together.
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(configDir, "Loom", "appearance.json")
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	choose(right, "Theme", "Light")
	awaitSettingsSave(t, right.desktop, right.tester, right.dispatcher, SettingTheme)
	assertUnifiedActionFailure(t, right.desktop, right.tester, "Couldn’t save appearance", "The previous appearance is still active. Choose a value to retry.")
	for _, v := range []*viewport{left, right} {
		assertAppearance(v, "Dark", true)
		if !v.tester.HasText("The previous Theme value is still in use.") {
			t.Fatal("appearance save failure was not shown")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".saved", path); err != nil {
		t.Fatal(err)
	}

	choose(left, "Theme", "Light")
	left.desktop.Close()
	for right.desktop.appearanceState().saving {
		awaitUpdate(t, left.dispatcher)()
	}
	assertAppearance(right, "Light", false)
	if got, err := repoconfig.LoadAppearance(); err != nil || got != (repoconfig.Appearance{Theme: "light", Density: "compact"}) {
		t.Fatalf("closing the origin window must preserve its accepted edit: %+v, %v", got, err)
	}
}
