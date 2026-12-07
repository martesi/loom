package nativeui

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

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

func TestNativeSettingsWritesStayFIFOAcrossModalSessions(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings write ordering", []paletteWorkspaceAsset{{name: "settings.png"}})
	settings := &service.SettingsService{}
	if err := settings.Set(workspace.Repository.Path, settingsImportModeKey, "move"); err != nil {
		t.Fatalf("seed import mode: %v", err)
	}
	firstWriteStarted := make(chan string, 2)
	releaseFirstWrite := make(chan struct{})
	var releaseOnce sync.Once
	openFirstWrite := func() { releaseOnce.Do(func() { close(releaseFirstWrite) }) }
	t.Cleanup(openFirstWrite)
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1,
		settingsSet: func(path, key, value string) error {
			firstWriteStarted <- value
			if value == "copy" {
				<-releaseFirstWrite
			}
			return settings.Set(path, key, value)
		},
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository settings: %v", err)
	}
	selectImportMode := func(value string) {
		t.Helper()
		control, found := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
		if !found || control.Disabled {
			t.Fatalf("import selector unavailable before choosing %s: %#v found=%t", value, control, found)
		}
		tester.ClickAt(control.Bounds.X+control.Bounds.W/2, control.Bounds.Y+control.Bounds.H/2)
		tester.Frame()
		if err := tester.Click(value); err != nil {
			t.Fatalf("select import mode %s: %v; text=%q", value, err, tester.Texts())
		}
	}
	selectImportMode("Copy")
	if got := <-firstWriteStarted; got != "copy" {
		t.Fatalf("first settings write = %q, want copy", got)
	}
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close Settings during save: %v", err)
	}
	openPaletteCommand(t, tester, "open settings")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("reopen repository settings: %v", err)
	}
	selectImportMode("Link")
	desktop.settingsWriteMu.Lock()
	queued := append([]settingsSaveRequest(nil), desktop.settingsWriteQueue...)
	desktop.settingsWriteMu.Unlock()
	if len(queued) != 1 || queued[0].value != "link" {
		t.Fatalf("second modal write queue = %#v; want Link behind the blocked Copy write", queued)
	}
	desktop.Close()
	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- desktop.WaitForShutdown(context.Background()) }()
	openFirstWrite()
	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatalf("wait for queued Settings writes during close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("window close did not drain queued Settings writes")
	}
	if got, err := settings.Get(workspace.Repository.Path, settingsImportModeKey); err != nil || got != "link" {
		t.Fatalf("final SQLite import mode = %q, %v; want the later Link value", got, err)
	}
}

func TestNativeSettingsIgnoresSaveCallbackFromClosedModalSession(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings callback fence", []paletteWorkspaceAsset{{name: "settings.png"}})
	desktop := &Desktop{
		workspace: workspace, generation: 1, settingsOpen: true, settingsSession: 2,
		settingsSaving: map[SettingKey]uint64{SettingImportMode: 1},
		settingsSnapshot: SettingsSnapshot{
			ImportMode: "move",
			Availability: map[SettingKey]SettingAvailability{
				SettingImportMode: {Saving: true},
			},
		},
	}
	desktop.runOnUI(func() {
		desktop.finishSettingsSaveOnUI(settingsSaveRequest{
			key: SettingImportMode, requestID: 1, session: 1,
			path: workspace.Repository.Path, generation: 1, value: "copy",
		}, nil)
	})
	availability := desktop.settingsSnapshot.Availability[SettingImportMode]
	if desktop.settingsSnapshot.ImportMode != "move" || !availability.Saving {
		t.Fatalf("prior-session callback changed reopened Settings: mode=%q availability=%+v", desktop.settingsSnapshot.ImportMode, availability)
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
