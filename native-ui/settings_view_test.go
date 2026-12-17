package nativeui

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsViewAppearanceKeyboardAndRepositoryStates(t *testing.T) {
	data := &SettingsSnapshot{
		Theme:          "system",
		RepositoryOpen: true, ImportMode: "copy", ViewLayoutWidth: "", GroupSpacing: "120",
		Shortcuts: []SettingsShortcut{{
			ID: "open", Label: "Open settings", Context: "Global", Category: "Application",
			Shortcut: "Ctrl+,", Customizable: true, Rebindable: true,
		}},
	}
	var changedTheme, changedShortcut string
	var rescans, invalidations int
	var groupSpacingChange string
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnThemeChange: func(value string) { changedTheme = value; data.Theme = value },
		OnShortcutSave: func(id string, chord shortcutChord) {
			changedShortcut = id + ":" + chord.label()
		},
		OnGroupSpacingChange: func(value string) {
			groupSpacingChange = value
			data.GroupSpacing = value
		},
		OnRescan:          func() { rescans++ },
		OnInvalidateCache: func() { invalidations++ },
	}), float32(900), float32(700))

	assertFound(t, tester, "Settings")
	if err := tester.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Appearance")
	assertFound(t, tester, "Theme")
	if _, found := tester.AccessByRole(ui.RolePopUpButton, "Density"); found || tester.HasText("Density") {
		t.Fatal("Appearance contains the retired Density field")
	}
	appearanceTab, ok := tester.AccessByRole(ui.RoleButton, "Appearance")
	if !ok || appearanceTab.Current != ui.CurrentPage || !appearanceTab.Focusable {
		t.Fatalf("Appearance tab accessibility = %#v found=%v", appearanceTab, ok)
	}
	writeScreenshot(t, "settings-appearance", tester.Image())

	clickSettingsSelector(t, tester, "Theme")
	if err := tester.Click("Dark"); err != nil {
		t.Fatalf("choose dark theme: %v; text=%q", err, tester.Texts())
	}
	if changedTheme != "dark" {
		t.Fatalf("theme callback = %q, want dark", changedTheme)
	}

	// Move backward through the two rail entries to activate the header action.
	if err := tester.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	if !tester.Focused("Appearance") {
		t.Fatal("clicking Appearance did not focus the tab")
	}
	tester.Key(ui.Shift, ui.KeyTab)
	tester.Key(ui.Shift, ui.KeyTab)
	if !tester.Focused("Keyboard Shortcuts") {
		t.Fatal("Shift+Tab did not reach Keyboard Shortcuts")
	}
	tester.Key(0, ui.KeyEnter)
	if !tester.HasText("Keyboard Shortcuts") || !tester.HasText("Open settings") {
		t.Fatalf("keyboard section did not appear after keyboard navigation: %q", tester.Texts())
	}
	keyboardTab, ok := tester.AccessByRole(ui.RoleButton, "Keyboard Shortcuts")
	if !ok || keyboardTab.Current != ui.CurrentPage {
		t.Fatalf("keyboard navigation did not mark the Keyboard section current: %#v found=%v", keyboardTab, ok)
	}
	if err := tester.Click("Change shortcut for Open settings"); err != nil {
		t.Fatalf("activate shortcut change: %v", err)
	}
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if changedShortcut != "open:Mod+B" {
		t.Fatalf("shortcut callback = %q, want open:Mod+B", changedShortcut)
	}
	writeScreenshot(t, "settings-keyboard", tester.Image())

	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	tester.Resize(float32(520), float32(720))
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Import files as", "View layout width", "Group spacing", "Rescan repository", "Invalidate cache"} {
		assertFound(t, tester, text)
	}
	assertFound(t, tester, "Use canvas width")
	assertFound(t, tester, "120 (default)")
	widthAccess, ok := tester.AccessByRole(ui.RolePopUpButton, "View layout width")
	if !ok || widthAccess.Value != "Use canvas width" {
		t.Fatalf("default width accessibility = %#v, found=%v", widthAccess, ok)
	}
	writeScreenshot(t, "settings-repository", tester.Image())
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	if invalidations != 0 {
		t.Fatalf("invalidation callback fired before confirmation: %d", invalidations)
	}
	assertFound(t, tester, "This deletes generated renditions only. It never deletes source files.")
	if err := tester.Click("Cancel"); err != nil {
		t.Fatalf("cancel invalidation: %v", err)
	}
	if invalidations != 0 {
		t.Fatalf("cancel fired invalidation callback: %d", invalidations)
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatalf("confirm invalidation: %v", err)
	}
	if rescans != 1 || invalidations != 1 {
		t.Fatalf("repository callbacks: rescan=%d invalidate=%d", rescans, invalidations)
	}
	clickSettingsSelector(t, tester, "Group spacing")
	if err := tester.Click("180"); err != nil {
		t.Fatal(err)
	}
	if groupSpacingChange != "180" {
		t.Fatalf("non-default group spacing override = %q, want 180", groupSpacingChange)
	}
	clickSettingsSelector(t, tester, "Group spacing")
	if err := tester.Click("120 (default)"); err != nil {
		t.Fatal(err)
	}
	if groupSpacingChange != "" {
		t.Fatalf("default group spacing override = %q, want empty override", groupSpacingChange)
	}
}

func TestSettingsViewRepositoryUnavailableAndBusyStates(t *testing.T) {
	data := &SettingsSnapshot{Theme: "system", BusyOperation: "rescan", Feedback: "No changes found."}
	rescanCalls, invalidateCalls := 0, 0
	snapshot := ui.NewSignal(data)
	tester := ui.NewTester(settingsViewWithSnapshot(snapshot.Get, SettingsActions{
		OnRescan: func() { rescanCalls++ }, OnInvalidateCache: func() { invalidateCalls++ },
	}, &SettingsViewState{}), float32(520), float32(420))
	assertContained(t, tester, "Settings", 520, 420)
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	tester.Resize(float32(520), float32(720))
	assertFound(t, tester, "Open a repository to use repository settings and actions.")
	if tester.HasText("Import files as") || tester.HasText("Rescan repository") {
		t.Fatalf("repository-only controls shown without an open repository: %q", tester.Texts())
	}

	open := *data
	open.RepositoryOpen = true
	snapshot.Set(&open)
	tester.Frame()
	assertFound(t, tester, "Rescanning…")
	assertFound(t, tester, "No changes found.")
	if access, ok := tester.AccessByRole(ui.RoleButton, "Rescanning…"); !ok || !access.Disabled {
		t.Fatalf("rescan action has no accessible button node: %#v", tester.AccessAll())
	}
	if err := tester.Click("Rescanning…"); err != nil {
		t.Logf("disabled rescan action rejected: %v", err)
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Logf("disabled invalidation action rejected: %v", err)
	}
	if rescanCalls != 0 || invalidateCalls != 0 {
		t.Fatalf("busy actions fired callbacks: rescan=%d invalidate=%d", rescanCalls, invalidateCalls)
	}
}

func TestSettingsViewPerSettingAvailabilityAndStorageFailure(t *testing.T) {
	data := &SettingsSnapshot{
		Theme:          "system",
		RepositoryOpen: true, ImportMode: "copy", ViewLayoutWidth: "", GroupSpacing: "120",
		StorageFailed: true,
		Availability: map[SettingKey]SettingAvailability{
			SettingTheme:           {LoadFailed: true},
			SettingViewLayoutWidth: {Saving: true},
			SettingImportMode:      {SaveFailed: true},
		},
	}
	var themeChanges, widthChanges, importChanges int
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnThemeChange:           func(string) { themeChanges++ },
		OnViewLayoutWidthChange: func(string) { widthChanges++ },
		OnImportModeChange:      func(string) { importChanges++ },
	}), float32(640), float32(520))

	if err := tester.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Could not load the Theme setting.")
	assertFound(t, tester, "Some settings are unavailable or unsaved.")
	if access, ok := tester.AccessByRole(ui.RolePopUpButton, "Theme"); !ok || !access.Disabled {
		t.Fatalf("Theme should be disabled: %#v found=%v", access, ok)
	}
	if err := tester.Click("Theme"); err != nil {
		t.Logf("disabled Theme input rejected: %v", err)
	}
	if themeChanges != 0 {
		t.Fatalf("unavailable Theme control fired %d callbacks", themeChanges)
	}

	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Some settings are unavailable or unsaved.")
	assertFound(t, tester, "The previous Import files as value is still in use.")
	assertFound(t, tester, "Saving View layout width…")
	if access, ok := tester.AccessByRole(ui.RolePopUpButton, "View layout width"); !ok || !access.Disabled {
		t.Fatalf("saving width selector should be disabled: %#v found=%v", access, ok)
	}
	if access, ok := tester.AccessByRole(ui.RolePopUpButton, "Import files as"); !ok || access.Disabled {
		t.Fatalf("save-failed import selector should allow a retry: %#v found=%v", access, ok)
	}
	if err := tester.Click("Keyboard Shortcuts"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Some settings are unavailable or unsaved.")
	if importChanges != 0 || widthChanges != 0 {
		t.Fatalf("unexpected callbacks: import=%d width=%d", importChanges, widthChanges)
	}
}

func TestSettingsViewConfirmationCanBeDismissedWithEscapeAndFitsNarrowWindow(t *testing.T) {
	data := &SettingsSnapshot{Theme: "system", RepositoryOpen: true}
	invalidations := 0
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnInvalidateCache: func() { invalidations++ },
	}), float32(360), float32(720))
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	assertContained(t, tester, "Rescan repository", 360, 720)
	assertContained(t, tester, "Invalidate cache", 360, 720)
	writeScreenshot(t, "settings-narrow-repository", tester.Image())
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Invalidate generated renditions?")
	writeScreenshot(t, "settings-narrow-confirmation", tester.Image())
	tester.Resize(320, 720)
	tester.Frame()
	if dialog, ok := tester.AccessByRole(ui.RoleDialog, "Invalidate generated renditions?"); !ok || dialog.Bounds.W != 288 {
		t.Fatalf("confirmation did not follow the resized window: %+v", dialog.Bounds)
	}
	tester.Key(0, ui.KeyEscape)
	if invalidations != 0 || tester.HasText("Invalidate generated renditions?") {
		t.Fatalf("Escape did not cancel confirmation: calls=%d text=%q", invalidations, tester.Texts())
	}
	tester.Resize(900, 720)
	tester.Frame()
	if rail, ok := tester.AccessNamed("Settings sections"); !ok || rail.Bounds.W != 176 {
		t.Fatalf("settings navigation did not move to its desktop rail: %+v", rail.Bounds)
	}
	for _, at := range tester.Untracked() {
		if strings.Contains(at, "settings_view.go:") {
			t.Errorf("settings read a one-time signal outside a binding at %s", at)
		}
	}
}

func TestSettingsViewSettingStatesBlockPointerAndKeyboardForEveryControl(t *testing.T) {
	keys := []SettingKey{
		SettingTheme,
		SettingImportMode, SettingViewLayoutWidth, SettingGroupSpacing,
	}
	states := []struct {
		name  string
		state SettingAvailability
	}{
		{name: "loading", state: SettingAvailability{Loading: true}},
		{name: "saving", state: SettingAvailability{Saving: true}},
		{name: "load failure", state: SettingAvailability{LoadFailed: true}},
	}
	controls := []struct {
		key  SettingKey
		page string
		name string
		role ui.AccessRole
	}{
		{SettingTheme, "Appearance", "Theme", ui.RolePopUpButton},
		{SettingImportMode, "Repository", "Import files as", ui.RolePopUpButton},
		{SettingViewLayoutWidth, "Repository", "View layout width", ui.RolePopUpButton},
		{SettingGroupSpacing, "Repository", "Group spacing", ui.RolePopUpButton},
	}
	for _, state := range states {
		for _, control := range controls {
			t.Run(state.name+"/"+string(control.key), func(t *testing.T) {
				availability := make(map[SettingKey]SettingAvailability, len(keys))
				for _, key := range keys {
					availability[key] = state.state
				}
				data := &SettingsSnapshot{
					Theme:          "system",
					RepositoryOpen: true, ImportMode: "copy", ViewLayoutWidth: "", GroupSpacing: "120",
					BusyOperation: "busy", Availability: availability,
				}
				callbacks := 0
				actions := SettingsActions{
					OnThemeChange:      func(string) { callbacks++ },
					OnImportModeChange: func(string) { callbacks++ }, OnViewLayoutWidthChange: func(string) { callbacks++ },
					OnGroupSpacingChange: func(string) { callbacks++ },
				}
				tester := ui.NewTester(SettingsView(data, actions), float32(720), float32(700))
				if err := tester.Click(control.page); err != nil {
					t.Fatal(err)
				}
				access, ok := tester.AccessByRole(control.role, control.name)
				if !ok || !access.Disabled || access.Focusable {
					t.Fatalf("%s state for %q: %#v, found=%v", state.name, control.name, access, ok)
				}
				tester.ClickAt(ui.Point{X: access.Bounds.X + access.Bounds.W/2, Y: access.Bounds.Y + access.Bounds.H/2})
				tester.Key(0, ui.KeyTab)
				tester.Key(0, ui.KeyEnter)
				if callbacks != 0 {
					t.Fatalf("disabled %s control %q fired %d callbacks", state.name, control.name, callbacks)
				}
			})
		}
	}
}

func TestSettingsViewNestedPanelConfirmationBoundsDismissalAndFocus(t *testing.T) {
	data := &SettingsSnapshot{
		Theme: "system", RepositoryOpen: true, GroupSpacing: "unknown",
	}
	invalidations := 0
	view := SettingsView(data, SettingsActions{OnInvalidateCache: func() { invalidations++ }})
	nested := func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(360), s.Height(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				view()
			})
		})
	}
	tester := ui.NewTester(nested, float32(900), float32(700))
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "120 (default)")
	scrollRepositoryActions(t, tester)
	spacing, ok := tester.AccessByRole(ui.RolePopUpButton, "Group spacing")
	if !ok || spacing.Value != "120 (default)" {
		t.Fatalf("unsupported group spacing did not normalize to default: %#v found=%v", spacing, ok)
	}
	for _, name := range []string{"Rescan repository", "Invalidate cache"} {
		access, ok := tester.AccessByRole(ui.RoleButton, name)
		if !ok || access.Bounds.W <= 0 || access.Bounds.H <= 0 || access.Bounds.X < 0 || access.Bounds.X+access.Bounds.W > 360 {
			t.Fatalf("nested narrow action %q bounds = %#v found=%v", name, access, ok)
		}
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	if !tester.Focused("Cancel") {
		t.Fatalf("confirmation did not move focus inside: %q", tester.Texts())
	}
	for _, name := range []string{"Invalidate generated renditions?", "Cancel", "Invalidate cache"} {
		access, ok := tester.AccessNamed(name)
		if !ok || access.Bounds.W <= 0 || access.Bounds.H <= 0 || access.Bounds.X < 0 || access.Bounds.X+access.Bounds.W > 900 || access.Bounds.Y < 0 || access.Bounds.Y+access.Bounds.H > 700 {
			t.Fatalf("confirmation element %q bounds = %#v found=%v", name, access, ok)
		}
	}
	dialog, dialogFound := tester.AccessByRole(ui.RoleDialog, "Invalidate generated renditions?")
	if !dialogFound || dialog.Bounds.W <= 0 || dialog.Bounds.H <= 0 || dialog.Bounds.X < 0 || dialog.Bounds.X+dialog.Bounds.W > 900 || dialog.Bounds.Y < 0 || dialog.Bounds.Y+dialog.Bounds.H > 700 {
		t.Fatalf("confirmation dialog bounds = %#v found=%v", dialog, dialogFound)
	}
	for _, name := range []string{"Cancel", "Invalidate cache"} {
		access, _ := tester.AccessByRole(ui.RoleButton, name)
		if access.Bounds.X < dialog.Bounds.X || access.Bounds.Y < dialog.Bounds.Y || access.Bounds.X+access.Bounds.W > dialog.Bounds.X+dialog.Bounds.W || access.Bounds.Y+access.Bounds.H > dialog.Bounds.Y+dialog.Bounds.H {
			t.Fatalf("confirmation action %q escapes dialog bounds: action=%#v dialog=%#v", name, access.Bounds, dialog.Bounds)
		}
	}
	cancel, _ := tester.AccessByRole(ui.RoleButton, "Cancel")
	confirm, _ := tester.AccessByRole(ui.RoleButton, "Invalidate cache")
	if cancel.Bounds.Y != confirm.Bounds.Y || cancel.Bounds.X+cancel.Bounds.W >= confirm.Bounds.X ||
		confirm.Bounds.X+confirm.Bounds.W < dialog.Bounds.X+dialog.Bounds.W-24 {
		t.Fatalf("confirmation actions do not share a right-aligned footer: cancel=%+v confirm=%+v", cancel.Bounds, confirm.Bounds)
	}
	writeScreenshot(t, "settings-nested-panel-confirmation", tester.Image())
	if err := tester.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if !tester.Focused("Invalidate cache") || invalidations != 0 {
		t.Fatalf("cancel did not restore focus to opener: focused=%v calls=%d", tester.Focused("Invalidate cache"), invalidations)
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Invalidate cache") {
		t.Fatal("Tab did not move focus to confirmation action")
	}
	tester.Key(0, ui.KeyEnter)
	if invalidations != 1 || !tester.Focused("Invalidate cache") {
		t.Fatalf("keyboard confirmation calls=%d opener-focused=%v", invalidations, tester.Focused("Invalidate cache"))
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	tester.ClickAt(ui.Point{X: 880, Y: 680})
	if invalidations != 1 || tester.HasText("Invalidate generated renditions?") || !tester.Focused("Invalidate cache") {
		t.Fatalf("outside click did not dismiss and restore focus: calls=%d text=%q focused=%v", invalidations, tester.Texts(), tester.Focused("Invalidate cache"))
	}
}

func clickSettingsSelector(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	node, ok := tester.AccessByRole(ui.RolePopUpButton, label)
	if !ok || node.Disabled {
		t.Fatalf("unavailable selector %q: %+v", label, node)
	}
	tester.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
	tester.Frame()
}
