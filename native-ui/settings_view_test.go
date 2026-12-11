package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsViewAppearanceKeyboardAndRepositoryStates(t *testing.T) {
	data := &SettingsSnapshot{
		Theme: "system", Density: "comfortable", ShowTitle: true, ShowResolution: true,
		RepositoryOpen: true, ImportMode: "copy", ViewLayoutWidth: "", GroupSpacing: "120",
		Shortcuts: []SettingsShortcut{{
			ID: "open", Label: "Open settings", Context: "Global", Category: "Application",
			Shortcut: "Ctrl+,", Customizable: true, Rebindable: true,
		}},
	}
	var changedTheme, changedShortcut string
	var showTitleChange *bool
	var rescans, invalidations int
	var groupSpacingChange string
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnThemeChange:     func(value string) { changedTheme = value; data.Theme = value },
		OnShowTitleChange: func(value bool) { showTitleChange = &value; data.ShowTitle = value },
		OnShortcutSave: func(id string, chord shortcutChord) {
			changedShortcut = id + ":" + chord.label()
		},
		OnGroupSpacingChange: func(value string) {
			groupSpacingChange = value
			data.GroupSpacing = value
		},
		OnRescan:          func() { rescans++ },
		OnInvalidateCache: func() { invalidations++ },
	}), 900, 700)

	assertFound(t, tester, "Settings")
	assertFound(t, tester, "Appearance")
	assertFound(t, tester, "Theme")
	assertFound(t, tester, "Density")
	assertFound(t, tester, "Show titles")
	assertFound(t, tester, "Show resolution")
	appearanceTab, ok := tester.AccessByRole(ui.RoleButton, "Appearance")
	if !ok || appearanceTab.Current != ui.CurrentPage || !appearanceTab.Focusable {
		t.Fatalf("Appearance tab accessibility = %#v found=%v", appearanceTab, ok)
	}
	assertContained(t, tester, "Show titles", 900, 700)
	writeScreenshot(t, "settings-appearance", tester.Image())

	// Checkbox and select are shared UI primitives, so synthetic pointer input
	// exercises their focus, selection, and callback paths.
	if err := tester.Click("Show titles"); err != nil {
		t.Fatal(err)
	}
	if showTitleChange == nil || *showTitleChange {
		t.Fatalf("title change = %v, want false", showTitleChange)
	}
	if err := tester.Click("Theme"); err != nil {
		t.Fatalf("open theme select: %v", err)
	}
	if err := tester.Click("Dark"); err != nil {
		t.Fatalf("choose dark theme: %v; text=%q", err, tester.Texts())
	}
	if changedTheme != "dark" {
		t.Fatalf("theme callback = %q, want dark", changedTheme)
	}

	// Tab and Enter follow the Settings section links without a mouse.
	if err := tester.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	if !tester.Focused("Appearance") {
		t.Fatal("clicking Appearance did not focus the tab")
	}
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Keyboard") {
		t.Fatal("Tab did not focus the next section link")
	}
	tester.Key(0, ui.KeyEnter)
	if !tester.HasText("Keyboard") || !tester.HasText("Open settings") {
		t.Fatalf("keyboard section did not appear after keyboard navigation: %q", tester.Texts())
	}
	keyboardTab, ok := tester.AccessByRole(ui.RoleButton, "Keyboard")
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
	tester.SetSize(520, 720)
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
	assertFound(t, tester, "This removes generated renditions only. It does not delete or change source files.")
	if err := tester.Click("Cancel"); err != nil {
		t.Fatalf("cancel invalidation: %v", err)
	}
	if invalidations != 0 {
		t.Fatalf("cancel fired invalidation callback: %d", invalidations)
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Confirm invalidation"); err != nil {
		t.Fatalf("confirm invalidation: %v", err)
	}
	if rescans != 1 || invalidations != 1 {
		t.Fatalf("repository callbacks: rescan=%d invalidate=%d", rescans, invalidations)
	}
	if err := tester.Click("Group spacing"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("180"); err != nil {
		t.Fatal(err)
	}
	if groupSpacingChange != "180" {
		t.Fatalf("non-default group spacing override = %q, want 180", groupSpacingChange)
	}
	if err := tester.Click("Group spacing"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("120 (default)"); err != nil {
		t.Fatal(err)
	}
	if groupSpacingChange != "" {
		t.Fatalf("default group spacing override = %q, want empty override", groupSpacingChange)
	}
}

func TestSettingsViewRepositoryUnavailableAndBusyStates(t *testing.T) {
	data := &SettingsSnapshot{Theme: "system", Density: "comfortable", BusyOperation: "rescan", Feedback: "No changes found."}
	rescanCalls, invalidateCalls := 0, 0
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnRescan: func() { rescanCalls++ }, OnInvalidateCache: func() { invalidateCalls++ },
	}), 520, 420)
	assertContained(t, tester, "Settings", 520, 420)
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	tester.SetSize(520, 720)
	assertFound(t, tester, "Open a repository to use repository settings and actions.")
	if tester.HasText("Import files as") || tester.HasText("Rescan repository") {
		t.Fatalf("repository-only controls shown without an open repository: %q", tester.Texts())
	}

	data.RepositoryOpen = true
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
		Theme: "system", Density: "comfortable", ShowTitle: true, ShowResolution: true,
		RepositoryOpen: true, ImportMode: "copy", ViewLayoutWidth: "", GroupSpacing: "120",
		StorageFailed: true,
		Availability: map[SettingKey]SettingAvailability{
			SettingTheme:      {LoadFailed: true},
			SettingDensity:    {Loading: true},
			SettingShowTitle:  {Saving: true},
			SettingImportMode: {SaveFailed: true},
		},
	}
	var themeChanges, densityChanges, titleChanges, importChanges int
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnThemeChange:      func(string) { themeChanges++ },
		OnDensityChange:    func(string) { densityChanges++ },
		OnShowTitleChange:  func(bool) { titleChanges++ },
		OnImportModeChange: func(string) { importChanges++ },
	}), 640, 520)

	assertFound(t, tester, "Could not load the Theme setting.")
	assertFound(t, tester, "Loading Density…")
	assertFound(t, tester, "Saving Show titles…")
	assertFound(t, tester, "Changes will not be saved on this device.")
	for _, item := range []struct {
		role ui.Role
		name string
	}{{ui.RolePopUpButton, "Theme"}, {ui.RolePopUpButton, "Density"}, {ui.RoleCheckBox, "Show titles"}} {
		access, ok := tester.AccessByRole(item.role, item.name)
		if !ok || !access.Disabled {
			t.Errorf("%q should be exposed as disabled, got %#v found=%v", item.name, access, ok)
		}
	}
	if err := tester.Click("Theme"); err != nil {
		t.Logf("disabled Theme input rejected: %v", err)
	}
	if themeChanges != 0 || densityChanges != 0 || titleChanges != 0 {
		t.Fatalf("unavailable controls fired callbacks: theme=%d density=%d title=%d", themeChanges, densityChanges, titleChanges)
	}

	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Changes will not be saved on this device.")
	assertFound(t, tester, "Could not save the Import files as setting.")
	if access, ok := tester.AccessByRole(ui.RolePopUpButton, "Import files as"); !ok || access.Disabled {
		t.Fatalf("save-failed import selector should allow a retry: %#v found=%v", access, ok)
	}
	if err := tester.Click("Keyboard"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Changes will not be saved on this device.")
	if importChanges != 0 {
		t.Fatalf("save-failed setting callback calls = %d, want none", importChanges)
	}
}

func TestSettingsViewConfirmationCanBeDismissedWithEscapeAndFitsNarrowWindow(t *testing.T) {
	data := &SettingsSnapshot{Theme: "system", Density: "comfortable", RepositoryOpen: true}
	invalidations := 0
	tester := ui.NewTester(SettingsView(data, SettingsActions{
		OnInvalidateCache: func() { invalidations++ },
	}), 360, 720)
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	assertContained(t, tester, "Rescan repository", 360, 720)
	assertContained(t, tester, "Invalidate cache", 360, 720)
	writeScreenshot(t, "settings-narrow-repository", tester.Image())
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "Confirm invalidation")
	writeScreenshot(t, "settings-narrow-confirmation", tester.Image())
	tester.Key(0, ui.KeyEscape)
	if invalidations != 0 || tester.HasText("Confirm invalidation") {
		t.Fatalf("Escape did not cancel confirmation: calls=%d text=%q", invalidations, tester.Texts())
	}
}

func TestSettingsViewSettingStatesBlockPointerAndKeyboardForEveryControl(t *testing.T) {
	keys := []SettingKey{
		SettingTheme, SettingDensity, SettingShowTitle, SettingShowResolution,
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
		role ui.Role
	}{
		{SettingTheme, "Appearance", "Theme", ui.RolePopUpButton},
		{SettingDensity, "Appearance", "Density", ui.RolePopUpButton},
		{SettingShowTitle, "Appearance", "Show titles", ui.RoleCheckBox},
		{SettingShowResolution, "Appearance", "Show resolution", ui.RoleCheckBox},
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
					Theme: "system", Density: "comfortable", ShowTitle: true, ShowResolution: true,
					RepositoryOpen: true, ImportMode: "copy", ViewLayoutWidth: "", GroupSpacing: "120",
					BusyOperation: "busy", Availability: availability,
				}
				callbacks := 0
				actions := SettingsActions{
					OnThemeChange: func(string) { callbacks++ }, OnDensityChange: func(string) { callbacks++ },
					OnShowTitleChange: func(bool) { callbacks++ }, OnShowResolutionChange: func(bool) { callbacks++ },
					OnImportModeChange: func(string) { callbacks++ }, OnViewLayoutWidthChange: func(string) { callbacks++ },
					OnGroupSpacingChange: func(string) { callbacks++ },
				}
				tester := ui.NewTester(SettingsView(data, actions), 720, 700)
				if control.page == "Repository" {
					if err := tester.Click("Repository"); err != nil {
						t.Fatal(err)
					}
				}
				access, ok := tester.AccessByRole(control.role, control.name)
				if !ok || !access.Disabled || access.Focusable {
					t.Fatalf("%s state for %q: %#v, found=%v", state.name, control.name, access, ok)
				}
				tester.ClickAt(access.Bounds.X+access.Bounds.W/2, access.Bounds.Y+access.Bounds.H/2)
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
		Theme: "system", Density: "comfortable", RepositoryOpen: true, GroupSpacing: "unknown",
	}
	invalidations := 0
	view := SettingsView(data, SettingsActions{OnInvalidateCache: func() { invalidations++ }})
	nested := func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Column(c).Width(360).FillHeight().Border(1, c.Theme().Border).Children(func() {
				view(c)
			})
		})
	}
	tester := ui.NewTester(nested, 900, 700)
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	assertFound(t, tester, "120 (default)")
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
	for _, name := range []string{"Invalidate generated renditions?", "Cancel", "Confirm invalidation"} {
		access, ok := tester.Access(name)
		if !ok || access.Bounds.W <= 0 || access.Bounds.H <= 0 || access.Bounds.X < 0 || access.Bounds.X+access.Bounds.W > 900 || access.Bounds.Y < 0 || access.Bounds.Y+access.Bounds.H > 700 {
			t.Fatalf("confirmation element %q bounds = %#v found=%v", name, access, ok)
		}
	}
	var dialog ui.AccessInfo
	dialogFound := false
	for _, access := range tester.AccessAll() {
		if access.Role == ui.RoleDialog {
			dialog, dialogFound = access, true
			break
		}
	}
	if !dialogFound || dialog.Bounds.W <= 0 || dialog.Bounds.H <= 0 || dialog.Bounds.X < 0 || dialog.Bounds.X+dialog.Bounds.W > 900 || dialog.Bounds.Y < 0 || dialog.Bounds.Y+dialog.Bounds.H > 700 {
		t.Fatalf("confirmation dialog bounds = %#v found=%v", dialog, dialogFound)
	}
	for _, name := range []string{"Cancel", "Confirm invalidation"} {
		access, _ := tester.AccessByRole(ui.RoleButton, name)
		if access.Bounds.X < dialog.Bounds.X || access.Bounds.Y < dialog.Bounds.Y || access.Bounds.X+access.Bounds.W > dialog.Bounds.X+dialog.Bounds.W || access.Bounds.Y+access.Bounds.H > dialog.Bounds.Y+dialog.Bounds.H {
			t.Fatalf("confirmation action %q escapes dialog bounds: action=%#v dialog=%#v", name, access.Bounds, dialog.Bounds)
		}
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
	if !tester.Focused("Confirm invalidation") {
		t.Fatal("Tab did not move focus to confirmation action")
	}
	tester.Key(0, ui.KeyEnter)
	if invalidations != 1 || !tester.Focused("Invalidate cache") {
		t.Fatalf("keyboard confirmation calls=%d opener-focused=%v", invalidations, tester.Focused("Invalidate cache"))
	}
	if err := tester.Click("Invalidate cache"); err != nil {
		t.Fatal(err)
	}
	tester.ClickAt(880, 680)
	if invalidations != 1 || tester.HasText("Confirm invalidation") || !tester.Focused("Invalidate cache") {
		t.Fatalf("outside click did not dismiss and restore focus: calls=%d text=%q focused=%v", invalidations, tester.Texts(), tester.Focused("Invalidate cache"))
	}
}
