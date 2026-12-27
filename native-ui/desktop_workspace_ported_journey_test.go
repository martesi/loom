package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// Port the default-and-persist scenario from settings.spec.ts using native
// Settings and its repository store rather than browser storage.
func TestNativeImportModeDefaultsAndPersistsAcrossRepositorySwitches(t *testing.T) {
	isolateConfigDir(t)
	const firstName = "Import Source"
	const secondName = "Import Destination"
	first := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), firstName)).Path
	second := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), secondName)).Path
	desktop, dispatcher, tester := openNativeArrangeJourney(t, first, 1200, 800)

	openImportSetting := func(want string) ui.AccessInfo {
		t.Helper()
		tester.Key(ui.Cmd, ui.KeyComma)
		tester.Frame()
		awaitSettingsLoad(t, desktop, tester, dispatcher)
		if err := tester.Click("Repository"); err != nil {
			t.Fatalf("open Repository settings: %v; %q", err, tester.Texts())
		}
		control, ok := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
		if !ok || control.Disabled || control.Value != want {
			t.Fatalf("import mode control = %#v, present=%t; want enabled %q", control, ok, want)
		}
		return control
	}
	closeSettings := func() {
		t.Helper()
		if err := tester.Click("Close settings"); err != nil {
			t.Fatalf("close Settings: %v", err)
		}
	}
	control := openImportSetting("Copy")
	tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
	tester.Frame()
	if err := tester.Click("Move"); err != nil {
		t.Fatalf("select Move import mode: %v; %q", err, tester.Texts())
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingImportMode)
	if saved, err := (&service.SettingsService{}).Get(first, settingsImportModeKey); err != nil || saved != "move" {
		t.Fatalf("saved import mode = %q, %v; want move", saved, err)
	}
	closeSettings()

	switchWorkspaceJourneyRepository(t, desktop, dispatcher, tester, secondName, second)
	openImportSetting("Copy")
	closeSettings()

	switchWorkspaceJourneyRepository(t, desktop, dispatcher, tester, firstName, first)
	openImportSetting("Move")
}

func switchWorkspaceJourneyRepository(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, name, path string) {
	t.Helper()
	if err := openRecentMenu(tester); err != nil {
		t.Fatalf("open repository switcher: %v; %q", err, tester.Texts())
	}
	option, ok := tester.AccessByRole(ui.RoleMenuItem, name)
	if !ok || option.Disabled {
		t.Fatalf("repository switch target %q missing or disabled: %#v, %q", name, option, tester.Texts())
	}
	if err := tester.Click(name); err != nil {
		t.Fatalf("switch to repository %q: %v", name, err)
	}
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()
	if desktop.workspace == nil || desktop.workspace.Repository.Path != path {
		t.Fatalf("repository switch did not open %q: %q", name, tester.Texts())
	}
}
