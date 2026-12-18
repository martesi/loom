package nativeui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

// The shipped command opens (rather than toggles) floating Assets.
func assetsShortcutLabelForTest(t *testing.T, view *ui.Tester) string {
	t.Helper()
	for _, label := range []string{"Open Assets", "Toggle Assets"} {
		if _, found := view.AccessByRole(ui.RoleButton, "Change shortcut for "+label); found {
			return label
		}
	}
	t.Fatal("mounted keyboard settings are missing the Assets shortcut")
	return ""
}

func TestNativeShortcutSaveFailureUsesUnifiedNotice(t *testing.T) {
	isolateConfigDir(t)
	workspace, _ := loadPaletteWorkspace(t, "Shortcut save notice", []paletteWorkspaceAsset{{name: "shortcut.png"}})
	d := &Desktop{workspace: workspace, page: assetsPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, d)
	tester := ui.NewTester(d.View, 1000, 740)
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, d, tester, dispatcher)
	clickNativeBatchTrashControl(t, tester, "Keyboard Shortcuts")
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "Loom", "shortcuts.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	clickNativeBatchTrashControl(t, tester, "Change shortcut for "+assetsShortcutLabelForTest(t, tester))
	tester.Key(ui.Shift, ui.KeyJ)
	tester.Frame()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.shortcutState().saving }, func() { tester.Frame() }, "shortcut save refusal")
	assertUnifiedActionFailure(t, d, tester, "Couldn’t save shortcut", "The previous shortcut is still active. Try again.")
	if d.shortcutState().overrides["toggle-assets"] != "" || d.shortcutState().feedback != "" {
		t.Fatal("failed save changed the active shortcut or duplicated the error")
	}
}

func TestNativeShortcutRebindPersistsAndResets(t *testing.T) {
	isolateConfigDir(t)
	workspace, _ := loadPaletteWorkspace(t, "Shortcuts", []paletteWorkspaceAsset{{name: "shortcut.png"}})
	text := ui.NewSignal("")
	newDesktop := func() (*Desktop, *queuedDispatcher, *ui.Tester) {
		d := NewDesktop(nil)
		d.workspace, d.page, d.generation = workspace, canvasPage, 1
		dispatcher := attachPaletteTestDispatcher(t, d)
		view := ui.NewTester(func() {
			d.View()
			// Keep an editable field in the same window scope, without a
			// modal that independently stops app shortcuts.
			if !d.settingsOpen {
				ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Right(3), s.Width(160)).Children(func() {
					ui.TextInput(text).Label("Editable test field")
				})
			}
		}, float32(1000), float32(740))
		view.Frame()
		return d, dispatcher, view
	}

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
		click(view, "Keyboard Shortcuts")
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
	label := assetsShortcutLabelForTest(t, view)
	change, reset := "Change shortcut for "+label, "Reset shortcut for "+label
	if _, ok := view.AccessByRole(ui.RoleButton, "Change shortcut for Fit selection"); ok {
		t.Fatal("Settings offered to rebind a fixed shortcut")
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
	view.Key(ui.Cmd, ui.KeyBackslash)
	view.Frame()
	view.Frame()
	if d.shortcuts.saving || !view.HasText(`Mod+\ is reserved for Toggle Focus Canvas.`) {
		t.Fatalf("conflicting key was not rejected: %q", view.Texts())
	}
	click(view, change)
	view.Key(ui.Cmd, ui.KeyX)
	view.Frame()
	save(d, dispatcher, view)
	click(view, "Close settings")
	view.Key(ui.Cmd, ui.KeyX)
	view.Frame()
	if !d.drawerAssetsVisibleOnUI() {
		t.Fatal("the formerly reserved shortcut did not open Assets")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	openKeyboard(d, dispatcher, view)
	click(view, change)
	view.KeyPress(ui.Cmd, ui.KeyJ)
	if d.shortcuts.saving || d.settingsState.recordingShortcut == "" {
		t.Fatal("the shortcut was submitted before key release")
	}
	view.KeyRelease(ui.Cmd|ui.Alt, ui.KeyJ)
	save(d, dispatcher, view)
	persisted, err := repoconfig.LoadShortcuts()
	if err != nil || persisted["toggle-assets"] != "Mod+Alt+J" {
		t.Fatalf("saved shortcuts = %v, %v", persisted, err)
	}
	click(view, "Close settings")
	view.Key(ui.Cmd, ui.KeyB)
	view.Frame()
	if d.drawerAssetsVisibleOnUI() {
		t.Fatal("the old shortcut still opened Assets")
	}
	click(view, "Editable test field")
	if !view.Focused("Editable test field") {
		t.Fatal("editable field did not take focus")
	}
	view.Key(ui.Cmd|ui.Alt, ui.KeyJ)
	view.Type("J")
	view.Frame()
	if d.drawerAssetsVisibleOnUI() || text.Peek() != "J" {
		t.Fatalf("app shortcut interrupted editing, text = %q", text.Peek())
	}

	d, dispatcher, view = newDesktop()
	view.Key(ui.Cmd|ui.Alt, ui.KeyJ)
	view.Frame()
	if !d.drawerAssetsVisibleOnUI() {
		t.Fatal("reopened desktop did not load the shortcut")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	openKeyboard(d, dispatcher, view)
	click(view, reset)
	save(d, dispatcher, view)
	click(view, "Close settings")
	view.Key(ui.Cmd, ui.KeyB)
	view.Frame()
	if !d.drawerAssetsVisibleOnUI() {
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
		d.workspace, d.page, d.generation = workspace, canvasPage, 1
		dispatcher := attachPaletteTestDispatcher(t, d)
		view := ui.NewTester(d.View, float32(1000), float32(740))
		view.Frame()
		return d, dispatcher, view
	}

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
		click(view, "Keyboard Shortcuts")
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
	label := assetsShortcutLabelForTest(t, va)
	change, reset := "Change shortcut for "+label, "Reset shortcut for "+label
	const secondChange = "Change shortcut for Toggle Focus Canvas"
	const secondID = "toggle-focus-canvas"
	click(va, change)
	va.Key(ui.Shift, ui.KeyJ)
	va.Frame()
	save(a, da, va)
	vb.Frame()
	if option, found := vb.AccessByRole(ui.RoleButton, change); !found || !strings.HasSuffix(option.Description, displayShortcutText("Shift+J")) {
		t.Fatal("second window's open Settings did not show the first change")
	}
	click(vb, secondChange)
	vb.Key(ui.Shift, ui.KeyJ)
	vb.Frame()
	vb.Frame()
	if !vb.HasText("Shift+J is reserved for " + label + ".") {
		t.Fatal("second window accepted a shortcut used in the first window")
	}
	click(vb, secondChange)
	vb.Key(ui.Shift, ui.KeyY)
	vb.Frame()
	save(b, db, vb)
	persisted, err := repoconfig.LoadShortcuts()
	if err != nil || persisted["toggle-assets"] != "Shift+J" || persisted[secondID] != "Shift+Y" {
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
	if err != nil || len(persisted) != 2 || persisted["toggle-assets"] != "Shift+U" || persisted[secondID] != "Shift+Y" {
		t.Fatalf("last change must replace only its shortcut: %v, %v", persisted, err)
	}
	for _, pair := range []struct {
		desktop *Desktop
		view    *ui.Tester
	}{{a, va}, {b, vb}} {
		pair.view.Frame()
		command, commandFound := pair.view.AccessByRole(ui.RoleButton, change)
		second, secondFound := pair.view.AccessByRole(ui.RoleButton, secondChange)
		if !commandFound || !secondFound || !strings.HasSuffix(command.Description, displayShortcutText("Shift+U")) ||
			!strings.HasSuffix(second.Description, displayShortcutText("Shift+Y")) {
			t.Fatal("open Settings did not show both latest bindings")
		}
		click(pair.view, "Close settings")
		pair.view.Key(ui.Shift, ui.KeyJ)
		pair.view.Frame()
		if pair.desktop.drawerAssetsVisibleOnUI() {
			t.Fatal("old shortcut still opened Assets")
		}
		pair.view.Key(ui.Shift, ui.KeyU)
		pair.view.Frame()
		if !pair.desktop.drawerAssetsVisibleOnUI() {
			t.Fatal("latest shortcut did not open Assets")
		}
		pair.view.Key(0, ui.KeyEscape)
		pair.view.Frame()
	}
	restarted := NewDesktop(nil)
	if chord, _ := restarted.effectiveShortcut("toggle-assets"); chord.label() != "Shift+U" {
		t.Fatalf("new app did not load the last Assets binding: %s", chord.label())
	}
	if chord, _ := restarted.effectiveShortcut(secondID); chord.label() != "Shift+Y" {
		t.Fatalf("new app did not load the Focus Canvas binding: %s", chord.label())
	}
	openKeyboard(a, da, va)
	click(va, reset)
	save(a, da, va)
	persisted, err = repoconfig.LoadShortcuts()
	if err != nil || len(persisted) != 1 || persisted[secondID] != "Shift+Y" {
		t.Fatalf("reset must keep the other window's change: %v, %v", persisted, err)
	}
}

func TestNativeRebindFocusAndAssetsLayouts(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedNativeModeFixture(t, "Rebind focus and Assets layouts")
	d, dispatcher, view := openNativeArrangeJourney(t, fixture.path, 1000, 800)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
		view.Frame()
	}
	if d.page != canvasPage {
		click("Canvas")
	}
	view.Key(ui.Cmd, ui.KeyComma)
	awaitSettingsLoad(t, d, view, dispatcher)
	click("Keyboard Shortcuts")
	dialog, dialogOK := view.AccessByRole(ui.RoleDialog, "Settings")
	scroll, scrollOK := view.AccessByRole(ui.RoleScroll, "")
	if !dialogOK || !scrollOK {
		t.Fatal("keyboard settings scroll view not found")
	}
	for _, item := range []struct {
		label string
		key   ui.Key
	}{
		{"Toggle Focus Canvas", ui.KeyJ},
		{"Show Assets gallery", ui.KeyU},
		{"Show Assets list", ui.KeyY},
	} {
		label := "Change shortcut for " + item.label
		for range 5 {
			button, ok := view.AccessByRole(ui.RoleButton, label)
			top := scroll.Bounds.Y
			bottom := min(top+scroll.Bounds.H, dialog.Bounds.Y+dialog.Bounds.H)
			center := button.Bounds.Y + button.Bounds.H/2
			if ok && center >= top && center < bottom {
				break
			}
			view.Scroll(ui.Point{X: scroll.Bounds.X + scroll.Bounds.W/2, Y: (top + bottom) / 2}, 0, scroll.Bounds.H/3)
			view.Frame()
		}
		click(label)
		if d.settingsState.recordingShortcut == "" || !view.Focused(label) {
			t.Fatalf("%s did not start recording", item.label)
		}
		view.Key(ui.Shift, item.key)
		view.Frame()
		for d.shortcutState().saving {
			awaitUpdate(t, dispatcher)()
			view.Frame()
		}
		if feedback := d.shortcutState().feedback; feedback != "" {
			t.Fatalf("%s edit failed: %s", item.label, feedback)
		}
	}
	saved, err := repoconfig.LoadShortcuts()
	if err != nil || saved["toggle-focus-canvas"] != "Shift+J" || saved["assets-gallery-view"] != "Shift+U" || saved["assets-list-view"] != "Shift+Y" {
		t.Fatalf("persisted shortcut edits = %v, %v", saved, err)
	}
	click("Close settings")
	view.Key(ui.Cmd, ui.KeyBackslash)
	view.Frame()
	if d.focusCanvas {
		t.Fatal("old shortcut still enters Focus Canvas")
	}
	view.Key(ui.Shift, ui.KeyJ)
	view.Frame()
	if !d.focusCanvas || !view.Focused("Canvas viewport") {
		t.Fatal("new shortcut did not enter Focus Canvas")
	}
	view.Key(ui.Shift, ui.KeyJ)
	view.Frame()
	if d.focusCanvas || !view.Focused("Canvas viewport") {
		t.Fatal("new shortcut did not exit Focus Canvas")
	}
	view.Key(ui.Cmd|ui.Shift, ui.Key1)
	view.Frame()
	if _, open := view.AccessByRole(ui.RoleRegion, "Assets drawer"); open || d.page != canvasPage {
		t.Fatal("old shortcut still opens Assets Gallery")
	}
	view.Key(ui.Shift, ui.KeyU)
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleList, "Asset gallery"); !ok || d.page != canvasPage {
		t.Fatal("new shortcut did not open Assets Gallery over Canvas")
	}
	view.Key(ui.Cmd|ui.Shift, ui.Key2)
	view.Frame()
	if !d.assetGallery {
		t.Fatal("old shortcut still opens Assets list")
	}
	view.Key(ui.Shift, ui.KeyY)
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleRegion, "Asset list"); !ok || d.assetGallery || d.page != canvasPage {
		t.Fatal("new shortcut did not open Assets list over Canvas")
	}
}
