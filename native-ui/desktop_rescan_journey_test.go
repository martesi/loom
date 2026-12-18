package nativeui

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeSettingsRescanReloadsSQLiteWorkspaceAndPromotesOnlyOnSuccess(t *testing.T) {
	var logs bytes.Buffer
	previousLogOutput := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousLogOutput) })
	workspace, _ := loadPaletteWorkspace(t, "Rescan journey", []paletteWorkspaceAsset{{name: "existing.png"}})
	desktop := &Desktop{workspace: workspace, page: assetsPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository settings: %v", err)
	}
	newAssetPath := filepath.Join(workspace.Repository.Path, "rescanned.png")
	writePNG(t, newAssetPath, color.RGBA{R: 200, G: 40, B: 150, A: 255})
	desktop.paletteRescan = func(context.Context, string) (int, error) {
		return 0, errors.New("injected rescan failure")
	}
	scrollRepositoryActions(t, tester)
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatalf("start failed repository rescan: %v", err)
	}
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.paletteRescanError != "The current workspace remains open. Try again." || len(desktop.workspace.Assets) != 1 {
		t.Fatalf("failed rescan changed workspace: error=%q assets=%d", desktop.paletteRescanError, len(desktop.workspace.Assets))
	}
	assertUnifiedActionFailure(t, desktop, tester, "Repository rescan failed", "The current workspace remains open. Try again.")
	if tester.HasText("injected rescan failure") || tester.HasText("Repository rescan failed:") {
		t.Fatalf("rescan failure feedback is missing: %q", tester.Texts())
	}
	if got := logs.String(); !strings.Contains(got, "operation=rescan category=other cause=injected rescan failure") {
		t.Fatalf("diagnostic does not include the operation and cause: %q", got)
	}
	for _, id := range desktop.paletteRecentIDs {
		if id == "rescan-repository" {
			t.Fatalf("failed rescan was promoted to recent: %v", desktop.paletteRecentIDs)
		}
	}

	clickNativeBatchTrashControl(t, tester, "Dismiss notification")
	if desktop.revealNotice.Peek().visible() || !desktop.settingsOpen {
		t.Fatal("dismissing a rescan failure also dismissed Settings")
	}
	desktop.paletteRescan = nil
	scrollRepositoryActions(t, tester)
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatalf("retry repository rescan: %v", err)
	}
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.paletteRescanError != "" || len(desktop.workspace.Assets) != 2 || !tester.HasText("Repository rescanned.") {
		t.Fatalf("successful rescan did not reload the current workspace: error=%q assets=%d texts=%q", desktop.paletteRescanError, len(desktop.workspace.Assets), tester.Texts())
	}
	if len(desktop.paletteRecentIDs) == 0 || desktop.paletteRecentIDs[0] != "rescan-repository" {
		t.Fatalf("successful rescan was not promoted to recent: %v", desktop.paletteRecentIDs)
	}
	found := false
	for _, row := range desktop.workspace.Assets {
		if row.FileName == "rescanned.png" {
			found = row.ID > 0
		}
	}
	if !found {
		t.Fatal("rescan did not load the newly registered SQLite asset")
	}
	images, err := service.ListImagesContext(context.Background(), workspace.Repository.Path, service.LibraryQuery{Status: "all"})
	if err != nil || len(images) != 2 {
		t.Fatalf("rescanned SQLite image count = %d, %v; want 2", len(images), err)
	}
}

func TestNativeRescanPreservesSettingsSettledWhileReplacementLoads(t *testing.T) {
	current, _ := loadPaletteWorkspace(t, "Rescan settings race", []paletteWorkspaceAsset{{name: "existing.png"}})
	current.LayoutWidthSetting = "1400"
	current.ConfiguredGroupSpacing = 240
	current.CanvasLayoutWidth = 1800
	current.GroupSpacing = 60
	settings := &service.SettingsService{}
	for key, value := range map[string]string{
		arrangeLayoutWidthSetting: "1400", arrangeGroupSpacingSetting: "240",
	} {
		if err := settings.Set(current.Repository.Path, key, value); err != nil {
			t.Fatal(err)
		}
	}
	replacement := *current
	replacement.LayoutWidthSetting = "1200"
	replacement.ConfiguredGroupSpacing = 120
	replacement.CanvasLayoutWidth = 1400
	replacement.GroupSpacing = 120
	desktop := &Desktop{
		workspace: current, page: canvasPage, generation: 4, repositorySessionID: 2,
		paletteRescanPending: true, paletteRescanRequest: 7,
		rescanSettingsSeq: map[SettingKey]uint64{
			SettingViewLayoutWidth: 3, SettingGroupSpacing: 4,
		},
		settingsWorkspaceSequence: map[SettingKey]uint64{
			SettingViewLayoutWidth: 4, SettingGroupSpacing: 5,
		},
	}
	desktop.runOnUI(func() {
		desktop.finishPaletteRescanOnUI(
			7, "rescan-repository", current.Repository, 4, &replacement, nil, 0,
		)
	})
	if desktop.workspace != &replacement || desktop.workspace.LayoutWidthSetting != "1400" ||
		desktop.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("rescan lost Settings settled during its load: workspace=%#v", desktop.workspace)
	}
	if desktop.workspace.CanvasLayoutWidth != 1800 || desktop.workspace.GroupSpacing != 60 {
		t.Fatalf("rescan applied configured settings to the active projection before transition: width=%g spacing=%g", desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
	for key, want := range map[string]string{
		arrangeLayoutWidthSetting: "1400", arrangeGroupSpacingSetting: "240",
	} {
		if got, err := settings.Get(current.Repository.Path, key); err != nil || got != want {
			t.Fatalf("rescanned setting %s = %q, %v; want %q", key, got, err, want)
		}
	}
	if desktop.repositorySessionID != 2 {
		t.Fatalf("same-repository rescan changed repository session: got %d, want 2", desktop.repositorySessionID)
	}
}

func TestNativeRescanKeepsNewProjectionWhenModeChangesDuringLoad(t *testing.T) {
	current, _ := loadPaletteWorkspace(t, "Rescan mode race", []paletteWorkspaceAsset{{name: "existing.png"}})
	current.Mode = string(workspaceToolbarView)
	current.CanvasLayoutWidth = 900
	current.GroupSpacing = 120
	replacement := *current
	replacement.Mode = string(workspaceToolbarEdit)
	replacement.CanvasLayoutWidth = 0
	replacement.GroupSpacing = 240
	desktop := &Desktop{
		workspace: current, page: canvasPage, generation: 4,
		paletteRescanPending: true, paletteRescanRequest: 8,
	}
	desktop.runOnUI(func() {
		desktop.finishPaletteRescanOnUI(
			8, "rescan-repository", current.Repository, 4, &replacement, nil, 0,
		)
	})
	if desktop.workspace != &replacement || desktop.workspace.Mode != string(workspaceToolbarEdit) ||
		desktop.workspace.CanvasLayoutWidth != 0 || desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("same-repository rescan restored stale View projection: workspace=%#v", desktop.workspace)
	}
}

func TestNativeRescanKeepsCommittedProjectionUntilArrangeOrViewTransition(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Rescan committed projection", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{
		layoutWidth: "1800", groupSpacing: "120",
	})
	settings := &service.SettingsService{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	initialArrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	initialArrange, found := desktop.owner.Outcome(initialArrangeID)
	if !found || initialArrange.Status != commandSucceeded || initialArrange.Arrange == nil ||
		initialArrange.Arrange.LayoutWidth != 1800 || initialArrange.Arrange.GroupSpacing != 120 {
		t.Fatalf("initial committed layout = %#v, found=%t", initialArrange, found)
	}
	if err := settings.Set(fixture.path, arrangeLayoutWidthSetting, "1400"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Set(fixture.path, arrangeGroupSpacingSetting, "240"); err != nil {
		t.Fatal(err)
	}
	desktop.runOnUI(func() { desktop.startPaletteRescanOnUI("rescan-repository") })
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.workspace.LayoutWidthSetting != "1400" || desktop.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("rescan did not load configured settings for the next operation: width=%q spacing=%g", desktop.workspace.LayoutWidthSetting, desktop.workspace.ConfiguredGroupSpacing)
	}
	if desktop.workspace.CanvasLayoutWidth != 1800 || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("rescan changed the active projection before a transition: width=%g spacing=%g", desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
	for key, want := range map[string]string{
		arrangeLayoutWidthSetting: "1400", arrangeGroupSpacingSetting: "240",
		canvasViewLayoutWidthSetting: "1800", canvasProjectionGroupSpacingSetting: "120",
	} {
		if got, err := settings.Get(fixture.path, key); err != nil || got != want {
			t.Fatalf("setting %s after rescan = %q, %v; want %q", key, got, err, want)
		}
	}

	arrangeID := clickNativeArrange(t, desktop, dispatcher, tester)
	arrange, found := desktop.owner.Outcome(arrangeID)
	if !found || arrange.Status != commandSucceeded || arrange.Arrange == nil ||
		arrange.Arrange.LayoutWidth != 1400 || arrange.Arrange.GroupSpacing != 240 {
		t.Fatalf("Arrange did not apply pending configured settings: %#v found=%t", arrange, found)
	}
	if desktop.workspace.CanvasLayoutWidth != 1400 || desktop.workspace.GroupSpacing != 240 {
		t.Fatalf("Arrange did not update the active projection: width=%g spacing=%g", desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
	if spacing, err := settings.Get(fixture.path, canvasProjectionGroupSpacingSetting); err != nil || spacing != "240" {
		t.Fatalf("Arrange did not persist projection group spacing: %q, %v", spacing, err)
	}
	editID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	edit, found := desktop.owner.Outcome(editID)
	if !found || edit.Status != commandSucceeded || edit.Mode == nil || edit.Mode.GroupSpacing != 240 {
		t.Fatalf("Edit transition did not apply configured group spacing: %#v found=%t", edit, found)
	}
	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	view, found := desktop.owner.Outcome(viewID)
	if !found || view.Status != commandSucceeded || view.Mode == nil || view.Mode.LayoutWidth != 1400 || view.Mode.GroupSpacing != 240 {
		t.Fatalf("View transition did not apply pending configured settings: %#v found=%t", view, found)
	}
	for key, want := range map[string]string{
		canvasViewLayoutWidthSetting: "1400", canvasProjectionGroupSpacingSetting: "240",
	} {
		if got, err := settings.Get(fixture.path, key); err != nil || got != want {
			t.Fatalf("View transition did not persist active projection setting %s: %q, %v; want %q", key, got, err, want)
		}
	}
}

func TestNativeRescanKeepsNewViewWidthPendingUntilCommit(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Legacy View width rescan", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.CanvasLayoutWidth != 0 {
		t.Fatalf("fresh workspace has an active committed width: %g", desktop.workspace.CanvasLayoutWidth)
	}
	sampledWidth := desktop.workspace.SampledCanvasLayoutWidth
	if err := settings.Set(fixture.path, arrangeLayoutWidthSetting, "1800"); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadWorkspace(desktop.workspace.Repository)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CanvasLayoutWidth != 0 {
		t.Fatalf("pending View width became active on reload: %g, want automatic width", loaded.CanvasLayoutWidth)
	}
	desktop.runOnUI(func() { desktop.startPaletteRescanOnUI("rescan-repository") })
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.workspace.LayoutWidthSetting != "1800" || desktop.workspace.CanvasLayoutWidth != 0 ||
		desktop.workspace.SampledCanvasLayoutWidth != sampledWidth {
		t.Fatalf("rescan activated the legacy fallback: configured=%q committed=%g sampled=%g want=%q/0/%g",
			desktop.workspace.LayoutWidthSetting, desktop.workspace.CanvasLayoutWidth,
			desktop.workspace.SampledCanvasLayoutWidth, "1800", sampledWidth)
	}
}

func TestNativeRescanPreservesAlreadyActiveLegacyViewWidthFallback(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Active legacy View width rescan", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	seedNativeRepositorySettings(t, fixture.path, map[string]string{arrangeLayoutWidthSetting: "1800"})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.Mode != string(workspaceToolbarView) || desktop.workspace.CanvasLayoutWidth != 1800 {
		t.Fatalf("legacy View projection before rescan = mode %q width %g, want view/1800",
			desktop.workspace.Mode, desktop.workspace.CanvasLayoutWidth)
	}
	desktop.runOnUI(func() { desktop.startPaletteRescanOnUI("rescan-repository") })
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.workspace.Mode != string(workspaceToolbarView) || desktop.workspace.CanvasLayoutWidth != 1800 {
		t.Fatalf("rescan changed active legacy View projection = mode %q width %g, want view/1800",
			desktop.workspace.Mode, desktop.workspace.CanvasLayoutWidth)
	}
}

func TestNativeFreshRepositoryKeepsSettingsPendingUntilViewTransition(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Fresh pending projection settings", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	settings := &service.SettingsService{}
	if err := settings.Set(fixture.path, canvasModeSetting, string(workspaceToolbarEdit)); err != nil {
		t.Fatal(err)
	}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.CanvasLayoutWidth != 0 || desktop.workspace.GroupSpacing != arrangeDefaultGroupSpacing {
		t.Fatalf("fresh repository has a committed projection without committed settings: width=%g spacing=%g", desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}

	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository Settings: %v", err)
	}
	selectSetting := func(label, value string, key SettingKey) {
		t.Helper()
		control, found := tester.AccessByRole(ui.RolePopUpButton, label)
		if !found || control.Disabled {
			t.Fatalf("%s selector is unavailable: %#v found=%t", label, control, found)
		}
		tester.ClickAt(ui.Point{X: control.Bounds.X + control.Bounds.W/2, Y: control.Bounds.Y + control.Bounds.H/2})
		tester.Frame()
		if err := tester.Click(value); err != nil {
			t.Fatalf("select %s %s: %v; texts=%q", label, value, err, tester.Texts())
		}
		awaitSettingsSave(t, desktop, tester, dispatcher, key)
	}
	selectSetting("View layout width", "1800", SettingViewLayoutWidth)
	selectSetting("Group spacing", "240", SettingGroupSpacing)
	if desktop.workspace.LayoutWidthSetting != "1800" || desktop.workspace.ConfiguredGroupSpacing != 240 ||
		desktop.workspace.CanvasLayoutWidth != 0 || desktop.workspace.GroupSpacing != arrangeDefaultGroupSpacing {
		t.Fatalf("Settings changed the active projection before transition: configured=%q/%g active=%g/%g",
			desktop.workspace.LayoutWidthSetting, desktop.workspace.ConfiguredGroupSpacing,
			desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing)
	}
	for key, want := range map[string]string{
		canvasViewLayoutWidthSetting: "", canvasProjectionGroupSpacingSetting: "",
	} {
		if got, err := settings.Get(fixture.path, key); err != nil || got != want {
			t.Fatalf("fresh committed projection setting %s = %q, %v; want empty", key, got, err)
		}
	}
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close repository Settings: %v", err)
	}
	desktop.runOnUI(func() { desktop.startPaletteRescanOnUI("rescan-repository") })
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	if desktop.workspace.CanvasLayoutWidth != 0 || desktop.workspace.GroupSpacing != arrangeDefaultGroupSpacing ||
		desktop.workspace.LayoutWidthSetting != "1800" || desktop.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("rescan activated pending Settings: workspace=%#v", desktop.workspace)
	}

	closeDesktopAndWait(t, desktop)
	reopened, reopenedDispatcher, reopenedTester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if reopened.workspace.Mode != string(workspaceToolbarEdit) || reopened.workspace.CanvasLayoutWidth != 0 ||
		reopened.workspace.GroupSpacing != arrangeDefaultGroupSpacing || reopened.workspace.LayoutWidthSetting != "1800" ||
		reopened.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("reopened fresh projection state = mode %q configured %q/%g active %g/%g",
			reopened.workspace.Mode, reopened.workspace.LayoutWidthSetting, reopened.workspace.ConfiguredGroupSpacing,
			reopened.workspace.CanvasLayoutWidth, reopened.workspace.GroupSpacing)
	}
	history := countNativeArrangeHistory(t, fixture.path)
	viewID := clickNativeCanvasMode(t, reopened, reopenedDispatcher, reopenedTester, string(workspaceToolbarView))
	view, found := reopened.owner.Outcome(viewID)
	if !found || view.Status != commandSucceeded || view.Mode == nil || view.Mode.LayoutWidth != 1800 ||
		view.Mode.GroupSpacing != 240 {
		t.Fatalf("direct View transition did not apply pending settings: %#v found=%t", view, found)
	}
	if got := countNativeArrangeHistory(t, fixture.path); got != history+1 {
		t.Fatalf("direct View transition history = %d, want %d; an Arrange must not be required", got, history+1)
	}
}

func TestNativeRescanInstallsWorkspaceBeforeLaterRepositoryCommands(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Rescan command ordering", []paletteWorkspaceAsset{{name: "existing.png"}})
	desktop := &Desktop{workspace: workspace, page: assetsPage, generation: 1}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	openRescan := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(openRescan)
	desktop.paletteRescan = func(context.Context, string) (int, error) {
		close(started)
		<-release
		return 0, nil
	}
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open repository settings: %v", err)
	}
	scrollRepositoryActions(t, tester)
	if err := tester.Click("Rescan repository"); err != nil {
		t.Fatalf("start serialized rescan: %v", err)
	}
	awaitSignal(t, started, "rescan operation start")

	laterStarted := make(chan struct{})
	defaultExecutor := desktop.executeRepositoryCommand
	desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
		if command.kind == placeCommand {
			close(laterStarted)
		}
		return defaultExecutor(command)
	})
	laterID, accepted := desktop.owner.Accept(repositoryCommand{kind: placeCommand, session: "after-rescan"})
	if !accepted {
		t.Fatal("later command was rejected")
	}
	select {
	case <-laterStarted:
		t.Fatal("later repository command started while rescan was still running")
	default:
	}

	openRescan()
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	awaitSignal(t, laterStarted, "command after workspace installation")
	awaitCommand(t, desktop.owner, laterID)
	if len(desktop.workspace.Assets) != 1 || desktop.paletteRescanPending {
		t.Fatalf("rescan UI state was not installed before next command: assets=%d pending=%t", len(desktop.workspace.Assets), desktop.paletteRescanPending)
	}
}

func TestNativeRescanPreservesCameraCommandQueuedBehindIt(t *testing.T) {
	for _, failSave := range []bool{false, true} {
		name := "save succeeds"
		if failSave {
			name = "save fails"
		}
		t.Run(name, func(t *testing.T) {
			workspace, _ := loadPaletteWorkspace(t, "Rescan camera intent", []paletteWorkspaceAsset{{name: "existing.png"}})
			images := &service.ImageService{}
			previous := service.Viewport{X: 11, Y: -8, Zoom: 1.25}
			if err := images.SetViewport(workspace.Repository.Path, previous); err != nil {
				t.Fatal(err)
			}
			workspace, err := LoadWorkspace(workspace.Repository)
			if err != nil {
				t.Fatal(err)
			}
			desktop := &Desktop{workspace: workspace, page: canvasPage, generation: 1}
			dispatcher := attachPaletteTestDispatcher(t, desktop)
			tester := ui.NewTester(desktop.View, float32(1000), float32(700))
			rescanStarted, releaseRescan := make(chan struct{}), make(chan struct{})
			var releaseRescanOnce sync.Once
			openRescan := func() { releaseRescanOnce.Do(func() { close(releaseRescan) }) }
			t.Cleanup(openRescan)
			desktop.paletteRescan = func(context.Context, string) (int, error) {
				close(rescanStarted)
				<-releaseRescan
				return 0, nil
			}
			tester.Key(ui.Cmd, ui.KeyComma)
			tester.Frame()
			awaitSettingsLoad(t, desktop, tester, dispatcher)
			if err := tester.Click("Repository"); err != nil {
				t.Fatalf("open Repository settings: %v", err)
			}
			scrollRepositoryActions(t, tester)
			if err := tester.Click("Rescan repository"); err != nil {
				t.Fatalf("start blocked rescan: %v", err)
			}
			awaitSignal(t, rescanStarted, "blocked repository rescan")

			cameraStarted, releaseCamera := make(chan struct{}), make(chan struct{})
			var releaseCameraOnce sync.Once
			openCamera := func() { releaseCameraOnce.Do(func() { close(releaseCamera) }) }
			t.Cleanup(openCamera)
			realExecute := desktop.executeRepositoryCommand
			desktop.owner.setExecutor(func(command repositoryCommand) (commandStatus, error) {
				if command.kind == setCameraCommand {
					close(cameraStarted)
					<-releaseCamera
					if failSave {
						return commandFailed, errors.New("rescan-held camera save failed")
					}
				}
				return realExecute(command)
			})
			next := service.Viewport{X: -37, Y: 24, Zoom: 1.6}
			desktop.changeCamera(next)
			cameraID := desktop.cameraCommandID
			if cameraID == 0 || desktop.workspace.Viewport != next || desktop.cameraStatus != "Saving camera…" {
				t.Fatalf("camera intent was not accepted behind rescan: id=%d viewport=%#v status=%q", cameraID, desktop.workspace.Viewport, desktop.cameraStatus)
			}

			openRescan()
			awaitPaletteRescan(t, desktop, tester, dispatcher)
			if desktop.cameraCommandID != cameraID || desktop.workspace.Viewport != next || desktop.cameraStatus != "Saving camera…" {
				t.Fatalf("rescan lost pending camera state: id=%d want=%d viewport=%#v status=%q", desktop.cameraCommandID, cameraID, desktop.workspace.Viewport, desktop.cameraStatus)
			}
			awaitSignal(t, cameraStarted, "camera command after rescan installation")
			if err := tester.Click("Close settings"); err != nil {
				t.Fatalf("close Settings before camera result: %v", err)
			}
			openCamera()
			awaitCommand(t, desktop.owner, cameraID)
			if failSave {
				wantStatus := "Camera not saved: rescan-held camera save failed"
				awaitCameraStatus(t, desktop, dispatcher, tester, wantStatus)
				if desktop.workspace.Viewport != next {
					t.Fatalf("failed camera did not retain visible intent: %#v, want %#v", desktop.workspace.Viewport, next)
				}
				persisted, err := images.GetViewport(workspace.Repository.Path)
				if err != nil || persisted == nil || *persisted != previous {
					t.Fatalf("failed camera save changed durable viewport: %#v, %v; want %#v", persisted, err, previous)
				}
				if !strings.HasPrefix(desktop.cameraStatus, "Camera not saved:") {
					t.Fatalf("camera save failure feedback was lost after rescan: %q", desktop.cameraStatus)
				}
				return
			}

			awaitCameraStatus(t, desktop, dispatcher, tester, "Camera saved.")
			if desktop.workspace.Viewport != next || desktop.cameraCommandID != cameraID {
				t.Fatalf("successful camera result did not reconcile the pending intent: id=%d viewport=%#v", desktop.cameraCommandID, desktop.workspace.Viewport)
			}
			persisted, err := images.GetViewport(workspace.Repository.Path)
			if err != nil || persisted == nil || *persisted != next {
				t.Fatalf("camera command was not persisted after rescan: %#v, %v; want %#v", persisted, err, next)
			}
		})
	}
}

func awaitPaletteRescan(t *testing.T, desktop *Desktop, tester *ui.Tester, dispatcher *queuedDispatcher) {
	t.Helper()
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.paletteRescanPending },
		func() { tester.Frame() }, "repository rescan")
}
