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
		for d.shortcutState().saving {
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

func TestNativeShortcutEditsAcrossOpenWindows(t *testing.T) {
	isolateConfigDir(t)
	workspace, _ := loadPaletteWorkspace(t, "Shortcuts", []paletteWorkspaceAsset{{name: "shortcut.png"}})
	var windows desktopWindows
	newDesktop := func() (*Desktop, *queuedDispatcher, *ui.Tester) {
		d := NewDesktop(nil)
		windows.shareShortcuts(d)
		d.workspace, d.page, d.generation = workspace, assetsPage, 1
		dispatcher := attachPaletteTestDispatcher(t, d)
		view := ui.NewTester(d.View, 1000, 740)
		view.Frame()
		return d, dispatcher, view
	}

	const change = "Change shortcut for Show commands"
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
		for d.shortcutState().saving {
			awaitUpdate(t, dispatcher)()
			view.Frame()
		}
		if state := d.shortcutState(); state.saving || state.feedback != "" {
			t.Fatalf("shortcut not saved: %q", state.feedback)
		}
	}
	a, da, va := newDesktop()
	b, db, vb := newDesktop()
	openKeyboard(a, da, va)
	openKeyboard(b, db, vb)
	click(va, change)
	va.Key(ui.Shift, ui.KeyJ)
	va.Frame()
	save(a, da, va)
	vb.Frame()
	if !vb.HasText("Shift+J") {
		t.Fatal("second window's open Settings did not show the first change")
	}
	click(vb, "Change shortcut for Toggle Inspector")
	vb.Key(ui.Shift, ui.KeyJ)
	vb.Frame()
	vb.Frame()
	if !vb.HasText("Shift+J is reserved for Show commands.") {
		t.Fatal("second window accepted a shortcut used in the first window")
	}
	click(vb, "Change shortcut for Toggle Inspector")
	vb.Key(ui.Shift, ui.KeyY)
	vb.Frame()
	save(b, db, vb)
	persisted, err := repoconfig.LoadShortcuts()
	if err != nil || persisted["show-commands"] != "Shift+J" || persisted["toggle-inspector"] != "Shift+Y" {
		t.Fatalf("expected both shortcut edits, got %v, %v", persisted, err)
	}
	click(va, change)
	click(vb, change)
	va.Key(ui.Shift, ui.KeyB)
	va.Frame()
	if !a.shortcutState().saving {
		t.Fatal("first window did not start the shared save")
	}
	vb.Key(ui.Shift, ui.KeyU)
	vb.Frame()
	if b.settingsState.pendingShortcut.key != ui.KeyU {
		t.Fatal("second window discarded its recorded key while saving")
	}
	save(a, da, va)
	vb.Frame()
	save(b, db, vb)
	persisted, err = repoconfig.LoadShortcuts()
	if err != nil || len(persisted) != 2 || persisted["show-commands"] != "Shift+U" || persisted["toggle-inspector"] != "Shift+Y" {
		t.Fatalf("last change must replace only its shortcut: %v, %v", persisted, err)
	}
	for _, pair := range []struct {
		desktop *Desktop
		view    *ui.Tester
	}{{a, va}, {b, vb}} {
		pair.view.Frame()
		if !pair.view.HasText("Shift+U") || !pair.view.HasText("Shift+Y") {
			t.Fatal("open Settings did not show both latest bindings")
		}
		click(pair.view, "Close settings")
		pair.view.Key(ui.Shift, ui.KeyJ)
		pair.view.Frame()
		if pair.desktop.palette.Open {
			t.Fatal("old shortcut still opened the palette")
		}
		pair.view.Key(ui.Shift, ui.KeyU)
		pair.view.Frame()
		if !pair.desktop.palette.Open {
			t.Fatal("latest shortcut did not open the palette")
		}
		pair.view.Key(0, ui.KeyEscape)
		pair.view.Frame()
	}
	restarted := NewDesktop(nil)
	if chord, _ := restarted.effectiveShortcut("show-commands"); chord.label() != "Shift+U" {
		t.Fatalf("new app did not load the last palette binding: %s", chord.label())
	}
	if chord, _ := restarted.effectiveShortcut("toggle-inspector"); chord.label() != "Shift+Y" {
		t.Fatalf("new app did not load the Inspector binding: %s", chord.label())
	}
	openKeyboard(a, da, va)
	click(va, "Reset shortcut for Show commands")
	save(a, da, va)
	persisted, err = repoconfig.LoadShortcuts()
	if err != nil || len(persisted) != 1 || persisted["toggle-inspector"] != "Shift+Y" {
		t.Fatalf("reset must keep the other window's change: %v, %v", persisted, err)
	}
}
