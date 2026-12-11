package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

func TestNativeShortcutRebindPersistsAndResets(t *testing.T) {
	isolateConfigDir(t)
	workspace, _ := loadPaletteWorkspace(t, "Shortcuts", []paletteWorkspaceAsset{{name: "shortcut.png"}})
	var text string
	newDesktop := func() (*Desktop, *queuedDispatcher, *ui.Tester) {
		d := NewDesktop(nil)
		d.workspace, d.page, d.generation = workspace, assetsPage, 1
		dispatcher := attachPaletteTestDispatcher(t, d)
		view := ui.NewTester(func(c *ui.Context) {
			d.View(c)
			// Keep an editable field in the same window scope, without a
			// modal that independently stops app shortcuts.
			if !d.settingsOpen && !d.palette.Open {
				ui.Box(c).Absolute().Top(3).Right(3).Width(160).Children(func() {
					ui.TextInput(c, &text).Label("Editable test field")
				})
			}
		}, 1000, 740)
		view.Frame()
		return d, dispatcher, view
	}

	const change = "Change shortcut for Show commands"
	const reset = "Reset shortcut for Show commands"
	click := func(view *ui.Tester, label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, view.Texts())
		}
		view.Frame()
	}
	openKeyboard := func(d *Desktop, dispatcher *queuedDispatcher, view *ui.Tester) {
		t.Helper()
		view.Key(ui.Cmd, ui.KeyComma)
		awaitSettingsLoad(t, d, view, dispatcher)
		click(view, "Keyboard")
	}
	save := func(d *Desktop, dispatcher *queuedDispatcher, view *ui.Tester) {
		t.Helper()
		for d.shortcuts.saving {
			awaitUpdate(t, dispatcher)()
			view.Frame()
		}
		if d.shortcuts.saving || d.shortcuts.feedback != "" {
			t.Fatalf("shortcut not saved: %q", d.shortcuts.feedback)
		}
	}
	d, dispatcher, view := newDesktop()
	openKeyboard(d, dispatcher, view)
	if unsupported, ok := view.AccessByRole(ui.RoleButton, "Change shortcut for Toggle Focus Canvas"); !ok || !unsupported.Disabled {
		t.Fatal("Settings offered to rebind an unsupported command")
	}
	click(view, change)
	if d.settingsState.recordingShortcut == "" || !view.Focused(change) {
		t.Fatalf("recorder did not start or focus: recording %q, focused %v", d.settingsState.recordingShortcut, view.Focused(change))
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if !d.settingsOpen || d.settingsState.recordingShortcut != "" {
		t.Fatalf("Escape should only cancel recording: settings %v, recording %q", d.settingsOpen, d.settingsState.recordingShortcut)
	}
	click(view, change)
	view.Key(ui.Cmd, ui.KeyI)
	view.Frame()
	view.Frame()
	if d.shortcuts.saving || !view.HasText("Mod+I is reserved for Toggle Inspector.") {
		t.Fatalf("conflicting key was not rejected: %q", view.Texts())
	}
	click(view, change)
	view.Key(ui.Shift, ui.KeyJ)
	view.Frame()
	save(d, dispatcher, view)
	persisted, err := repoconfig.LoadShortcuts()
	if err != nil || persisted["show-commands"] != "Shift+J" {
		t.Fatalf("saved shortcuts = %v, %v", persisted, err)
	}
	click(view, "Close settings")
	view.Key(ui.Cmd, ui.KeyK)
	view.Frame()
	if d.palette.Open {
		t.Fatal("the old shortcut still opened the palette")
	}
	click(view, "Editable test field")
	if !view.Focused("Editable test field") {
		t.Fatal("editable field did not take focus")
	}
	view.Key(ui.Shift, ui.KeyJ)
	view.Type("J")
	view.Frame()
	if d.palette.Open || text != "J" {
		t.Fatalf("app shortcut interrupted editing, text = %q", text)
	}

	d, dispatcher, view = newDesktop()
	view.Key(ui.Shift, ui.KeyJ)
	view.Frame()
	if !d.palette.Open {
		t.Fatal("reopened desktop did not load the shortcut")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	openKeyboard(d, dispatcher, view)
	click(view, reset)
	save(d, dispatcher, view)
	click(view, "Close settings")
	view.Key(ui.Cmd, ui.KeyK)
	view.Frame()
	if !d.palette.Open {
		t.Fatal("reset did not restore the default shortcut")
	}
	persisted, err = repoconfig.LoadShortcuts()
	if err != nil || len(persisted) != 0 {
		t.Fatalf("reset did not remove the saved override: %v, %v", persisted, err)
	}
}
