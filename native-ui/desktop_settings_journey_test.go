package nativeui

import (
	"errors"
	"sync"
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
	viewWidthSelector, found := tester.AccessByRole(ui.RolePopUpButton, "View layout width")
	if !found || viewWidthSelector.Disabled {
		t.Fatalf("loaded View layout width selector is unavailable: %#v found=%t", viewWidthSelector, found)
	}
	tester.ClickAt(viewWidthSelector.Bounds.X+viewWidthSelector.Bounds.W/2, viewWidthSelector.Bounds.Y+viewWidthSelector.Bounds.H/2)
	tester.Frame()
	if err := tester.Click("2400"); err != nil {
		t.Fatalf("select configured View layout width: %v; text=%q", err, tester.Texts())
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingViewLayoutWidth)
	if got, err := settings.Get(workspace.Repository.Path, settingsViewWidthKey); err != nil || got != "2400" {
		t.Fatalf("saved configured View layout width = %q, %v; want 2400", got, err)
	}
	if desktop.workspace.LayoutWidthSetting != "2400" || desktop.workspace.CanvasLayoutWidth != 2400 {
		t.Fatalf("saved View layout width did not reconcile workspace state: configured=%q width=%g", desktop.workspace.LayoutWidthSetting, desktop.workspace.CanvasLayoutWidth)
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

func TestNativeSettingsLoadsWaitForPriorWritesAndReconcileClosedSessionSaves(t *testing.T) {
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
	selectGroupSpacing := func(value string) {
		t.Helper()
		control, found := tester.AccessByRole(ui.RolePopUpButton, "Group spacing")
		if !found || control.Disabled {
			t.Fatalf("group spacing selector unavailable before choosing %s: %#v found=%t", value, control, found)
		}
		tester.ClickAt(control.Bounds.X+control.Bounds.W/2, control.Bounds.Y+control.Bounds.H/2)
		tester.Frame()
		if err := tester.Click(value); err != nil {
			t.Fatalf("select group spacing %s: %v; text=%q", value, err, tester.Texts())
		}
	}
	// The Copy write blocks the queue; the Group spacing write must remain
	// behind it in the same modal session.
	selectGroupSpacing("240")
	desktop.settingsQueueMu.Lock()
	queued := append([]settingsQueueOperation(nil), desktop.settingsQueue...)
	desktop.settingsQueueMu.Unlock()
	if len(queued) != 1 || queued[0].save == nil || queued[0].save.key != SettingGroupSpacing || queued[0].save.value != "240" {
		t.Fatalf("second modal write queue = %#v; want Group spacing 240 behind the blocked Copy write", queued)
	}
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close Settings with queued writes: %v", err)
	}
	openPaletteCommand(t, tester, "open settings")
	if !settingsLoadPending(desktop) {
		t.Fatal("reopened Settings did not wait for the prior FIFO writes")
	}
	openFirstWrite()
	awaitUpdate(t, dispatcher)() // stale Copy save callback
	awaitUpdate(t, dispatcher)() // stale Group spacing save callback
	if desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("closed-session Group spacing callback did not reconcile workspace: %g", desktop.workspace.GroupSpacing)
	}
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if got := <-firstWriteStarted; got != "240" {
		t.Fatalf("second settings write = %q, want queued Group spacing 240", got)
	}
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open Repository settings after reload: %v", err)
	}
	if !desktop.settingsOpen || desktop.settingsSnapshot.ImportMode != "copy" || desktop.settingsSnapshot.GroupSpacing != "240" {
		t.Fatalf("reopened Settings did not reload completed saves: open=%t snapshot=%+v", desktop.settingsOpen, desktop.settingsSnapshot)
	}
	if desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("closed-session Group spacing save left stale workspace layout value %g", desktop.workspace.GroupSpacing)
	}
	importControl, found := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
	if !found || importControl.Value != "Copy" {
		t.Fatalf("reopened import mode control = %#v found=%t; want Copy", importControl, found)
	}
	spacingControl, found := tester.AccessByRole(ui.RolePopUpButton, "Group spacing")
	if !found || spacingControl.Value != "240" {
		t.Fatalf("reopened Group spacing control = %#v found=%t; want 240", spacingControl, found)
	}
	if got, err := settings.Get(workspace.Repository.Path, settingsImportModeKey); err != nil || got != "copy" {
		t.Fatalf("reopened SQLite import mode = %q, %v; want Copy", got, err)
	}
	if got, err := settings.Get(workspace.Repository.Path, arrangeGroupSpacingSetting); err != nil || got != "240" {
		t.Fatalf("reopened SQLite Group spacing = %q, %v; want 240", got, err)
	}

	// The reopened control now shows the durable Copy value, so Move is a
	// reliable subsequent edit rather than a stale no-op.
	selectImportMode("Move")
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingImportMode)
	if got, err := settings.Get(workspace.Repository.Path, settingsImportModeKey); err != nil || got != "move" {
		t.Fatalf("subsequent SQLite import mode = %q, %v; want Move", got, err)
	}
	if desktop.settingsSnapshot.ImportMode != "move" || desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("newer Settings edit or Group spacing was clobbered: snapshot=%+v groupSpacing=%g", desktop.settingsSnapshot, desktop.workspace.GroupSpacing)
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

func TestNativeSettingsStaleSaveDoesNotOverwriteNewerWorkspaceSetting(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings stale workspace save", []paletteWorkspaceAsset{{name: "settings.png"}})
	workspace.GroupSpacing = 360
	desktop := &Desktop{
		workspace: workspace, generation: 4,
		settingsWorkspaceSequence: map[SettingKey]uint64{SettingGroupSpacing: 2},
	}
	desktop.runOnUI(func() {
		desktop.finishSettingsSaveOnUI(settingsSaveRequest{
			key: SettingGroupSpacing, sequence: 1, session: 1,
			path: workspace.Repository.Path, generation: 4, value: "240",
		}, nil)
	})
	if workspace.GroupSpacing != 360 {
		t.Fatalf("stale Group spacing callback overwrote newer workspace value: %g, want 360", workspace.GroupSpacing)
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
