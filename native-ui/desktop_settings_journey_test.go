package nativeui

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeSettingsSaveFailureRemainsVisibleAfterDialogCloses(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings closed before save", []paletteWorkspaceAsset{{name: "settings.png"}})
	started, release := make(chan struct{}), make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	desktop := &Desktop{workspace: workspace, page: canvasPage, generation: 1,
		settingsSet: func(string, string, string) error {
			close(started)
			<-release
			return errors.New("injected delayed settings failure")
		},
	}
	var logs bytes.Buffer
	oldLog := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldLog) })
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	t.Cleanup(releaseOnce)
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatal(err)
	}
	control, found := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
	if !found || control.Disabled {
		t.Fatalf("import selector unavailable: %#v", control)
	}
	tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
	tester.Frame()
	if err := tester.Click("Move"); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, started, "accepted Settings write")
	if err := tester.Click("Close settings"); err != nil {
		t.Fatal(err)
	}
	releaseOnce()
	awaitUpdate(t, dispatcher)()
	tester.Frame()
	const want = "Could not save Import files as. The previous value is still in use. Open Settings to retry."
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t save settings", want)
	if desktop.settingsOpen || !tester.HasText(want) || tester.HasText("injected delayed settings failure") {
		t.Fatalf("workspace should show a safe save failure without reopening Settings: %q", tester.Texts())
	}
	if got := logs.String(); !strings.Contains(got, "operation=save_repository_setting setting=import_mode cause=injected delayed settings failure") {
		t.Fatalf("missing detailed developer log: %q", got)
	}
}

func TestNativeSettingsKeepsUnrelatedActionNoticeReachable(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings toast host", []paletteWorkspaceAsset{{name: "settings.png"}})
	desktop := &Desktop{workspace: workspace, page: canvasPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	t.Cleanup(tester.Close)
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	const title, reason = "Couldn’t copy files", "The clipboard couldn’t accept the files."
	desktop.runOnUI(func() { desktop.showWorkspaceActionFailureOnUI(title, reason) })
	tester.Frame()
	assertUnifiedActionFailure(t, desktop, tester, title, reason)
	if err := tester.Hover("Action failure"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Minute)
	assertUnifiedActionFailure(t, desktop, tester, title, reason)
	if err := tester.Click("Dismiss notification"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if desktop.currentWorkspaceRevealNotice().visible() || !desktop.settingsOpen {
		t.Fatal("Dismissing an unrelated notice should leave Settings open.")
	}
}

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
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if !desktop.settingsOpen || desktop.settingsState.ActiveTab != settingsTabRepository {
		t.Fatalf("Settings did not open on Repository: open=%t tab=%d", desktop.settingsOpen, desktop.settingsState.ActiveTab)
	}
	if err := tester.Click("App"); err != nil {
		t.Fatal(err)
	}
	if theme, ok := tester.AccessByRole(ui.RolePopUpButton, "Theme"); !ok || theme.Disabled || theme.Value != "System" {
		t.Fatalf("default Theme is not visible and enabled: %#v found=%t", theme, ok)
	}
	if density, ok := tester.AccessByRole(ui.RolePopUpButton, "Density"); ok || tester.HasText("Density") {
		t.Fatalf("retired Density is still visible: %#v found=%t", density, ok)
	}
	for _, label := range []string{"Show titles", "Show resolution"} {
		if _, found := tester.AccessByRole(ui.RoleCheckBox, label); found || tester.HasText(label) {
			t.Errorf("canceled hover control is present: %s", label)
		}
		if tester.HasText(label + " is not available in the native preview.") {
			t.Errorf("canceled hover notice is present: %s", label)
		}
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
	activeWidthBeforeSave := desktop.workspace.CanvasLayoutWidth
	tester.ClickAt(ui.Point{X: viewWidthSelector.Bounds.X + viewWidthSelector.Bounds.W/2, Y: viewWidthSelector.Bounds.Y + viewWidthSelector.Bounds.H/2})
	tester.Frame()
	if err := tester.Click("2400"); err != nil {
		t.Fatalf("select configured View layout width: %v; text=%q", err, tester.Texts())
	}
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingViewLayoutWidth)
	if got, err := settings.Get(workspace.Repository.Path, settingsViewWidthKey); err != nil || got != "2400" {
		t.Fatalf("saved configured View layout width = %q, %v; want 2400", got, err)
	}
	if desktop.workspace.LayoutWidthSetting != "2400" || desktop.workspace.CanvasLayoutWidth != activeWidthBeforeSave {
		t.Fatalf("saved View width changed active projection before a View transition: configured=%q width=%g", desktop.workspace.LayoutWidthSetting, desktop.workspace.CanvasLayoutWidth)
	}
	importSelector, found := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
	if !found || importSelector.Disabled {
		t.Fatalf("loaded import selector is unavailable: %#v found=%t", importSelector, found)
	}
	tester.ClickAt(ui.Point{X: importSelector.Bounds.X + importSelector.Bounds.W/2, Y: importSelector.Bounds.Y + importSelector.Bounds.H/2})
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
	if desktop.settingsOpen || !tester.Focused("Workspace page") {
		t.Fatalf("Settings did not restore the command opener: open=%t focused=%t", desktop.settingsOpen, tester.Focused("Workspace page"))
	}
	runWorkspaceCommand(t, desktop, tester, "show-shortcuts")
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if desktop.settingsState.ActiveTab != settingsTabKeyboard {
		t.Fatalf("shortcut reference opened on tab %d, want Keyboard", desktop.settingsState.ActiveTab)
	}
	keyboard, ok := tester.AccessByRole(ui.RoleButton, "Keyboard Shortcuts")
	assetsLabel := assetsShortcutLabelForTest(t, tester)
	if !ok || keyboard.Current != ui.CurrentPage || !tester.HasText(assetsLabel) {
		t.Fatalf("persistent keyboard shortcut reference is missing: tab=%#v texts=%q", keyboard, tester.Texts())
	}
	if rebind, ok := tester.AccessByRole(ui.RoleButton, "Change shortcut for "+assetsLabel); !ok || rebind.Disabled {
		t.Fatalf("supported shortcut rebinding is not available: %#v found=%t", rebind, ok)
	}
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close shortcut reference: %v", err)
	}
	if !tester.Focused("Workspace page") {
		t.Fatal("closing the shortcut reference did not restore workspace focus")
	}
}

func TestNativeSettingsActionIsNotRecentWhenItsLoadFails(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings load failure", []paletteWorkspaceAsset{{name: "failure.png"}})
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1,
		settingsGet: func(string, string) (string, error) { return "", errors.New("injected settings load failure") },
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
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
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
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
		tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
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
		tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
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
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	if !settingsLoadPending(desktop) {
		t.Fatal("reopened Settings did not wait for the prior FIFO writes")
	}
	openFirstWrite()
	awaitUpdate(t, dispatcher)() // stale Copy save callback
	awaitUpdate(t, dispatcher)() // stale Group spacing save callback
	if desktop.workspace.ConfiguredGroupSpacing != 240 || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("closed-session Group spacing callback changed active projection: configured=%g active=%g", desktop.workspace.ConfiguredGroupSpacing, desktop.workspace.GroupSpacing)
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
	if desktop.workspace.ConfiguredGroupSpacing != 240 || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("closed-session Group spacing save changed active projection: configured=%g active=%g", desktop.workspace.ConfiguredGroupSpacing, desktop.workspace.GroupSpacing)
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
	if desktop.settingsSnapshot.ImportMode != "move" || desktop.workspace.ConfiguredGroupSpacing != 240 || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("newer Settings edit or Group spacing was clobbered: snapshot=%+v configured=%g active=%g", desktop.settingsSnapshot, desktop.workspace.ConfiguredGroupSpacing, desktop.workspace.GroupSpacing)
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
			key: SettingImportMode, requestID: 1, session: 1, repositorySessionID: 0,
			path: workspace.Repository.Path, value: "copy",
		}, nil)
	})
	availability := desktop.settingsSnapshot.Availability[SettingImportMode]
	if desktop.settingsSnapshot.ImportMode != "move" || !availability.Saving {
		t.Fatalf("prior-session callback changed reopened Settings: mode=%q availability=%+v", desktop.settingsSnapshot.ImportMode, availability)
	}
}

func TestNativeSettingsStaleSaveDoesNotOverwriteNewerWorkspaceSetting(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings stale workspace save", []paletteWorkspaceAsset{{name: "settings.png"}})
	workspace.ConfiguredGroupSpacing = 360
	desktop := &Desktop{
		workspace: workspace, generation: 4,
		settingsWorkspaceSequence: map[SettingKey]uint64{SettingGroupSpacing: 2},
	}
	desktop.runOnUI(func() {
		desktop.finishSettingsSaveOnUI(settingsSaveRequest{
			key: SettingGroupSpacing, sequence: 1, session: 1, repositorySessionID: 0,
			path: workspace.Repository.Path, value: "240",
		}, nil)
	})
	if workspace.ConfiguredGroupSpacing != 360 {
		t.Fatalf("stale Group spacing callback overwrote newer configured value: %g, want 360", workspace.ConfiguredGroupSpacing)
	}
}

func TestNativeSettingsSaveReconcilesAfterFailedNavigation(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings failed navigation", []paletteWorkspaceAsset{{name: "settings.png"}})
	workspace.CanvasLayoutWidth = 1700
	workspace.GroupSpacing = 120
	desktop := &Desktop{
		workspace: workspace, generation: 8, repositorySessionID: 3,
		settingsOpen: true, settingsSession: 2, settingsSaving: map[SettingKey]uint64{SettingViewLayoutWidth: 1},
		settingsSnapshot: SettingsSnapshot{Availability: map[SettingKey]SettingAvailability{
			SettingViewLayoutWidth: {Saving: true},
		}},
	}
	// Failed navigation advances the navigation generation but leaves the same
	// repository session mounted.
	desktop.generation++
	desktop.runOnUI(func() {
		desktop.finishSettingsSaveOnUI(settingsSaveRequest{
			key: SettingViewLayoutWidth, requestID: 1, sequence: 1, session: 2,
			repositorySessionID: 3, path: workspace.Repository.Path, value: "2400",
		}, nil)
	})
	availability := desktop.settingsSnapshot.Availability[SettingViewLayoutWidth]
	if workspace.LayoutWidthSetting != "2400" || workspace.CanvasLayoutWidth != 1700 {
		t.Fatalf("save completion was lost or changed the active projection after failed navigation: configured=%q active=%g", workspace.LayoutWidthSetting, workspace.CanvasLayoutWidth)
	}
	if availability.Saving || availability.SaveFailed || desktop.settingsSnapshot.ViewLayoutWidth != "2400" {
		t.Fatalf("failed-navigation save did not settle in the open Settings session: availability=%+v snapshot=%+v", availability, desktop.settingsSnapshot)
	}
}

func TestNativeSettingsCanRetrySaveFailureInSameSession(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings save retry", []paletteWorkspaceAsset{{name: "settings.png"}})
	settings := &service.SettingsService{}
	writes := 0
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1,
		settingsSet: func(path, key, value string) error {
			writes++
			if writes == 1 {
				return errors.New("injected first save failure")
			}
			return settings.Set(path, key, value)
		},
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository settings: %v", err)
	}
	selectImportMode := func(value string) {
		t.Helper()
		control, found := tester.AccessByRole(ui.RolePopUpButton, "Import files as")
		if !found || control.Disabled {
			t.Fatalf("import selector unavailable for %s: %#v found=%t", value, control, found)
		}
		tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
		tester.Frame()
		if err := tester.Click(value); err != nil {
			t.Fatalf("select import mode %s: %v; text=%q", value, err, tester.Texts())
		}
	}
	selectImportMode("Move")
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingImportMode)
	const failure = "Could not save Import files as. The previous value is still in use. Choose a value to retry."
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t save settings", failure)
	if !desktop.settingsSnapshot.Availability[SettingImportMode].SaveFailed || desktop.settingsSnapshot.Feedback != "" ||
		tester.HasText("injected first save failure") {
		t.Fatalf("failed save lost field recovery or duplicated raw error inline: %+v", desktop.settingsSnapshot)
	}
	selectImportMode("Move")
	tester.Frame()
	assertUnifiedActionFailure(t, desktop, tester, "Couldn’t save settings", failure)
	awaitSettingsSave(t, desktop, tester, dispatcher, SettingImportMode)
	if desktop.settingsSnapshot.Availability[SettingImportMode].SaveFailed || desktop.settingsSnapshot.ImportMode != "move" || writes != 2 ||
		desktop.revealNotice.Peek().visible() {
		t.Fatalf("same-session retry did not save successfully: availability=%+v snapshot=%+v writes=%d", desktop.settingsSnapshot.Availability[SettingImportMode], desktop.settingsSnapshot, writes)
	}
	if got, err := settings.Get(workspace.Repository.Path, settingsImportModeKey); err != nil || got != "move" {
		t.Fatalf("retried import mode = %q, %v; want link", got, err)
	}
}

func TestNativeSettingsSaveFailureDuringShutdownIsReported(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings shutdown failure", []paletteWorkspaceAsset{{name: "settings.png"}})
	started, release := make(chan struct{}), make(chan struct{})
	wantErr := errors.New("injected shutdown settings failure")
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1, settingsOpen: true, settingsSession: 1,
		settingsSnapshot: SettingsSnapshot{Availability: map[SettingKey]SettingAvailability{
			SettingImportMode: {},
		}},
		settingsSet: func(string, string, string) error {
			close(started)
			<-release
			return wantErr
		},
	}
	attachPaletteTestDispatcher(t, desktop)
	desktop.runOnUI(func() {
		desktop.saveSettingsValueOnUI(SettingImportMode, settingsImportModeKey, "move")
	})
	awaitSignal(t, started, "accepted Settings write")
	desktop.Close()
	close(release)
	err := desktop.WaitForShutdown(context.Background())
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "native settings save failed during shutdown") {
		t.Fatalf("shutdown did not report the accepted Settings failure: %v", err)
	}
}

func TestNativeSettingsSaveFailureQueuedBeforeCloseIsReported(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Settings queued shutdown failure", []paletteWorkspaceAsset{{name: "settings.png"}})
	wantErr := errors.New("injected pre-close settings failure")
	desktop := &Desktop{
		workspace: workspace, page: assetsPage, generation: 1, settingsOpen: true, settingsSession: 1,
		settingsSnapshot: SettingsSnapshot{Availability: map[SettingKey]SettingAvailability{
			SettingImportMode: {},
		}},
		settingsSet: func(string, string, string) error { return wantErr },
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	desktop.runOnUI(func() {
		desktop.saveSettingsValueOnUI(SettingImportMode, settingsImportModeKey, "move")
	})
	queuedFinish := awaitUpdate(t, dispatcher)
	desktop.Close()
	queuedFinish()

	err := desktop.WaitForShutdown(context.Background())
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "native settings save failed during shutdown") {
		t.Fatalf("shutdown lost the pre-close Settings failure while its UI callback was queued: %v", err)
	}
}

func runWorkspaceCommand(t *testing.T, d *Desktop, tester *ui.Tester, id string) {
	t.Helper()
	runInTestWorkspace(t, d, tester, func() { d.runPaletteActionOnUI(id) })
}

func runInTestWorkspace(t *testing.T, d *Desktop, tester *ui.Tester, action func()) {
	t.Helper()
	tester.Frame()
	if len(d.presentations) != 1 {
		t.Fatalf("expected one mounted workspace, got %d", len(d.presentations))
	}
	for presentation := range d.presentations {
		presentation.context.Post(func() { d.runOnUI(action) })
	}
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

func TestNativeModeWaitsForSettingsSaveAfterModalCloses(t *testing.T) {
	isolateConfigDir(t)
	fixture := seedNativeModeFixture(t, "Mode waits for settings")
	d, dispatch, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	d.runOnUI(func() {
		d.settingsSet = func(string, string, string) error {
			close(started)
			<-release
			return nil
		}
		d.settingsOpen = true
		d.settingsSnapshot.Availability = map[SettingKey]SettingAvailability{}
		d.saveSettingsValueOnUI(SettingGroupSpacing, arrangeGroupSpacingSetting, "180")
		d.closeSettingsOnUI()
	})
	awaitSignal(t, started, "accepted Settings write")
	tester.Frame()
	if button, found := tester.AccessByRole(ui.RoleToggleButton, "Edit"); !found || !button.Disabled {
		t.Fatalf("closed modal exposed a competing mode switch: %+v", button)
	}
	unblock()
	awaitRepositoryPhase(t, dispatch, func() bool { return d.settingsPendingSaves != 0 }, tester.Frame, "closed Settings write")
	clickNativeCanvasMode(t, d, dispatch, tester, "edit")
}
