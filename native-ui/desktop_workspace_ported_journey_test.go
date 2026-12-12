package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// Port the repository switch scenario from prompt-library.spec.ts. Prompt
// creation through the native Inspector is not part of this browse-only port.
func TestNativePromptLibraryStaysIsolatedAcrossRepositorySwitches(t *testing.T) {
	isolateConfigDir(t)
	const populatedName = "Prompt Source"
	const emptyName = "Prompt Destination"
	const promptName = "Repository one prompt"
	const promptText = "A private fixture prompt"
	const row = promptName + ", 0 uses"
	populated, imageCount := seedPromptLibraryRepository(t, populatedName, []promptLibraryFixtureSeed{
		{name: promptName, text: promptText},
	})
	empty, _ := seedPromptLibraryRepository(t, emptyName, nil)

	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, populated, populatedName, imageCount)
	openLibrary := func() {
		t.Helper()
		openPromptLibraryFromToolbar(t, tester)
		awaitPromptLibraryLoaded(t, desktop, dispatcher, tester)
		if _, ok := tester.AccessByRole(ui.RoleDialog, "Prompt library"); !ok {
			t.Fatalf("Prompt library dialog did not open: %q", tester.Texts())
		}
	}
	closeLibrary := func() {
		t.Helper()
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if _, open := tester.AccessByRole(ui.RoleDialog, "Prompt library"); open {
			t.Fatal("Escape did not close Prompt library")
		}
	}
	openLibrary()
	if err := tester.Click(row); err != nil {
		t.Fatalf("select populated repository prompt: %v; %q", err, tester.Texts())
	}
	tester.Frame()
	if !tester.HasText(promptText) {
		t.Fatalf("populated repository prompt detail is missing: %q", tester.Texts())
	}
	closeLibrary()

	switchWorkspaceJourneyRepository(t, desktop, dispatcher, tester, emptyName, empty)
	openLibrary()
	if !tester.HasText("No saved prompts yet.") || tester.HasText(row) || tester.HasText(promptText) {
		t.Fatalf("the empty repository exposed prompts from the prior repository: %q", tester.Texts())
	}
	closeLibrary()

	switchWorkspaceJourneyRepository(t, desktop, dispatcher, tester, populatedName, populated)
	openLibrary()
	replacePromptLibrarySearch(t, tester, promptName)
	if !tester.HasText(row) || tester.HasText("No saved prompts yet.") {
		t.Fatalf("switching back did not restore the saved prompt: %q", tester.Texts())
	}
}

// Port the default-and-persist scenario from settings.spec.ts using native
// Settings and its repository store rather than browser storage.
func TestNativeImportModeDefaultsAndPersistsAcrossRepositorySwitches(t *testing.T) {
	isolateConfigDir(t)
	const firstName = "Import Source"
	const secondName = "Import Destination"
	first, imageCount := seedPromptLibraryRepository(t, firstName, nil)
	second, _ := seedPromptLibraryRepository(t, secondName, nil)
	desktop, dispatcher, tester := newPromptLibraryDesktop(t)
	openPromptLibraryRepositoryFromRecent(t, desktop, dispatcher, tester, first, firstName, imageCount)

	openImportSetting := func(want string) ui.AccessInfo {
		t.Helper()
		openPaletteCommand(t, tester, "open settings")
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
	if err := tester.Click("Link"); err != nil {
		t.Fatalf("select Link import mode: %v; %q", err, tester.Texts())
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingImportMode)
	if saved, err := (&service.SettingsService{}).Get(first, settingsImportModeKey); err != nil || saved != "link" {
		t.Fatalf("saved import mode = %q, %v; want link", saved, err)
	}
	closeSettings()

	switchWorkspaceJourneyRepository(t, desktop, dispatcher, tester, secondName, second)
	openImportSetting("Copy")
	closeSettings()

	switchWorkspaceJourneyRepository(t, desktop, dispatcher, tester, firstName, first)
	openImportSetting("Link")
}

func switchWorkspaceJourneyRepository(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester, name, path string) {
	t.Helper()
	if err := tester.Click("Switch repository"); err != nil {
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
