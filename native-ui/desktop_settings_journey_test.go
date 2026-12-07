package nativeui

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeSettingsLoadsAndSavesRepositoryValuesFromSQLite(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings SQLite", []paletteWorkspaceAsset{{name: "settings.png"}})
	settings := &service.SettingsService{}
	for key, value := range map[string]string{
		settingsImportModeKey: "move", settingsViewWidthKey: "1800", arrangeGroupSpacingSetting: "240",
	} {
		if err := settings.Set(workspace.Repository.Path, key, value); err != nil {
			t.Fatalf("seed repository setting %q: %v", key, err)
		}
	}
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1,
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if !desktop.settingsOpen || desktop.settingsState.ActiveTab != settingsTabAppearance {
		t.Fatalf("Settings did not open on Appearance: open=%t tab=%d", desktop.settingsOpen, desktop.settingsState.ActiveTab)
	}
	if len(desktop.paletteRecentIDs) != 1 || desktop.paletteRecentIDs[0] != "open-settings" {
		t.Fatalf("successful Settings load was not promoted to recents: %v", desktop.paletteRecentIDs)
	}
	if theme, ok := tester.AccessByRole(ui.RolePopUpButton, "Theme"); !ok || !theme.Disabled {
		t.Fatalf("unwired Theme control is not visible and disabled: %#v found=%t", theme, ok)
	}
	if density, ok := tester.AccessByRole(ui.RolePopUpButton, "Density"); !ok || !density.Disabled {
		t.Fatalf("unwired Density control is not visible and disabled: %#v found=%t", density, ok)
	}

	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("select Repository settings: %v", err)
	}
	for label, want := range map[string]string{
		"Import files as": "Move", "View layout width": "1800", "Group spacing": "240",
	} {
		control, ok := tester.AccessByRole(ui.RolePopUpButton, label)
		if !ok || control.Value != want {
			t.Errorf("loaded %s = %#v found=%t; want %q", label, control, ok, want)
		}
	}
	importSelector, found := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
	if !found || importSelector.Disabled {
		t.Fatalf("loaded import selector is unavailable: %#v found=%t", importSelector, found)
	}
	tester.ClickAt(importSelector.Bounds.X+importSelector.Bounds.W/2, importSelector.Bounds.Y+importSelector.Bounds.H/2)
	tester.Frame()
	if err := tester.Click("Copy"); err != nil {
		t.Fatalf("select new Import mode: %v; text=%q", err, tester.Texts())
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingImportMode)
	if got, err := settings.Get(workspace.Repository.Path, settingsImportModeKey); err != nil || got != "copy" {
		t.Fatalf("saved SQLite import mode = %q, %v; want copy", got, err)
	}
	if desktop.settingsState.ActiveTab != settingsTabRepository {
		t.Fatalf("saving a setting changed selected tab to %d", desktop.settingsState.ActiveTab)
	}

	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close Settings: %v", err)
	}
	if desktop.settingsOpen || !tester.Focused("Show commands") {
		t.Fatalf("Settings did not restore the command opener: open=%t focused=%t", desktop.settingsOpen, tester.Focused("Show commands"))
	}
	openPaletteCommand(t, tester, "show shortcuts")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if desktop.settingsState.ActiveTab != settingsTabKeyboard {
		t.Fatalf("shortcut reference opened on tab %d, want Keyboard", desktop.settingsState.ActiveTab)
	}
	keyboard, ok := tester.AccessByRole(ui.RoleTab, "Keyboard")
	if !ok || !keyboard.Selected || !tester.HasText("Show commands") {
		t.Fatalf("persistent keyboard shortcut reference is missing: tab=%#v texts=%q", keyboard, tester.Texts())
	}
	if rebind, ok := tester.AccessByRole(ui.RoleButton, "Change shortcut for Show commands"); !ok || !rebind.Disabled {
		t.Fatalf("unwired shortcut rebinding is not visibly disabled: %#v found=%t", rebind, ok)
	}
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close shortcut reference: %v", err)
	}
	if !tester.Focused("Show commands") {
		t.Fatal("closing the shortcut reference did not restore palette focus")
	}
}

func TestNativeSettingsActionIsNotRecentWhenItsLoadFails(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings load failure", []paletteWorkspaceAsset{{name: "failure.png"}})
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1,
		settingsGet: func(string, string) (string, error) { return "", errors.New("injected settings load failure") },
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if !desktop.settingsSnapshot.StorageFailed || len(desktop.paletteRecentIDs) != 0 {
		t.Fatalf("failed Settings load state=%+v recents=%v; failed action must not be promoted", desktop.settingsSnapshot, desktop.paletteRecentIDs)
	}
}

func openPaletteCommand(t *testing.T, tester *ui.Tester, query string) {
	t.Helper()
	if !tester.HasText("Command palette") {
		if err := tester.Click("Show commands"); err != nil {
			t.Fatalf("open command palette: %v", err)
		}
	}
	tester.Type(query)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
}

func awaitSettingsLoad(t *testing.T, desktop *Desktop, tester *ui.Tester, dispatcher *queuedDispatcher) {
	t.Helper()
	for settingsLoadPending(desktop) {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
}

func settingsLoadPending(desktop *Desktop) bool {
	for _, key := range []SettingKey{SettingImportMode, SettingViewLayoutWidth, SettingGroupSpacing} {
		if desktop.settingsSnapshot.Availability[key].Loading {
			return true
		}
	}
	return false
}

func awaitSettingsSave(t *testing.T, desktop *Desktop, tester *ui.Tester, dispatcher *queuedDispatcher, key SettingKey) {
	t.Helper()
	for desktop.settingsSnapshot.Availability[key].Saving {
		awaitUpdate(t, dispatcher)()
		tester.Frame()
	}
}
