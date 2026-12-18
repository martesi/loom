package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativePreSliceAProjectionSpacingSurvivesPendingSettingsAndReload(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Legacy projection spacing", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	seedNativeRepositorySettings(t, fixture.path, map[string]string{
		canvasModeSetting:         string(workspaceToolbarView),
		arrangeLayoutWidthSetting: "1800", arrangeGroupSpacingSetting: "180",
	})
	settings := &service.SettingsService{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	assertNativeActiveProjection(t, desktop, 1800, 180)

	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open Repository Settings: %v", err)
	}
	selectNativeSetting(t, desktop, dispatcher, tester, "View layout width", "2400", SettingViewLayoutWidth)
	selectNativeSetting(t, desktop, dispatcher, tester, "Group spacing", "240", SettingGroupSpacing)
	assertNativeActiveProjection(t, desktop, 1800, 180)
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "", canvasProjectionGroupSpacingSetting: "",
		canvasLegacyViewLayoutWidthSetting: "1800", canvasLegacyGroupSpacingSetting: "180",
	})
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close Repository Settings: %v", err)
	}

	desktop.runOnUI(func() { desktop.startPaletteRescanOnUI("rescan-repository") })
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	assertNativeActiveProjection(t, desktop, 1800, 180)
	desktop.runOnUI(func() {
		desktop.modeReconciliationRequired = true
		desktop.modeStatus = "Canvas state is out of sync."
		dispatcher.Invalidate()
	})
	tester.Frame()
	reload := clickNativeCanvasReload(t, desktop, dispatcher, tester)
	if reload.Status != commandSucceeded || desktop.modeReconciliationRequired {
		t.Fatalf("authoritative legacy projection reload = %#v; reconciliation=%t", reload, desktop.modeReconciliationRequired)
	}
	assertNativeActiveProjection(t, desktop, 1800, 180)

	closeDesktopAndWait(t, desktop)
	desktop, dispatcher, tester = openNativeArrangeJourney(t, fixture.path, 1280, 800)
	assertNativeActiveProjection(t, desktop, 1800, 180)
	if desktop.workspace.LayoutWidthSetting != "2400" || desktop.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("reopened pending settings = %q/%g, want 2400/240", desktop.workspace.LayoutWidthSetting, desktop.workspace.ConfiguredGroupSpacing)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "", canvasProjectionGroupSpacingSetting: "",
		canvasLegacyViewLayoutWidthSetting: "1800", canvasLegacyGroupSpacingSetting: "180",
	})

	editID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarEdit))
	edit, found := desktop.owner.Outcome(editID)
	if !found || edit.Status != commandSucceeded || edit.Mode == nil || edit.Mode.GroupSpacing != 240 {
		t.Fatalf("Edit transition did not commit pending spacing: %#v found=%t", edit, found)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "", canvasProjectionGroupSpacingSetting: "240",
		canvasLegacyViewLayoutWidthSetting: "1800", canvasLegacyGroupSpacingSetting: "",
	})
	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	view, found := desktop.owner.Outcome(viewID)
	if !found || view.Status != commandSucceeded || view.Mode == nil || view.Mode.LayoutWidth != 2400 || view.Mode.GroupSpacing != 240 {
		t.Fatalf("View transition did not commit pending settings: %#v found=%t", view, found)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "2400", canvasProjectionGroupSpacingSetting: "240",
		canvasLegacyViewLayoutWidthSetting: "", canvasLegacyGroupSpacingSetting: "",
	})
}

func TestNativeFreshViewKeepsPendingSettingsUntilArrange(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Fresh View pending projection", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	seedNativeRepositorySettings(t, fixture.path, map[string]string{canvasModeSetting: string(workspaceToolbarView)})
	settings := &service.SettingsService{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	assertNativeActiveProjection(t, desktop, 0, arrangeDefaultGroupSpacing)

	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	awaitSettingsLoad(t, desktop, tester, dispatcher)
	if err := tester.Click("Repository"); err != nil {
		t.Fatalf("open Repository Settings: %v", err)
	}
	selectNativeSetting(t, desktop, dispatcher, tester, "View layout width", "1800", SettingViewLayoutWidth)
	selectNativeSetting(t, desktop, dispatcher, tester, "Group spacing", "240", SettingGroupSpacing)
	assertNativeActiveProjection(t, desktop, 0, arrangeDefaultGroupSpacing)
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "", canvasProjectionGroupSpacingSetting: "",
		canvasLegacyViewLayoutWidthSetting: "0", canvasLegacyGroupSpacingSetting: "120",
	})
	if err := tester.Click("Close settings"); err != nil {
		t.Fatalf("close Repository Settings: %v", err)
	}
	desktop.runOnUI(func() { desktop.startPaletteRescanOnUI("rescan-repository") })
	awaitPaletteRescan(t, desktop, tester, dispatcher)
	assertNativeActiveProjection(t, desktop, 0, arrangeDefaultGroupSpacing)

	closeDesktopAndWait(t, desktop)
	desktop, dispatcher, tester = openNativeArrangeJourney(t, fixture.path, 1280, 800)
	assertNativeActiveProjection(t, desktop, 0, arrangeDefaultGroupSpacing)
	if desktop.workspace.LayoutWidthSetting != "1800" || desktop.workspace.ConfiguredGroupSpacing != 240 {
		t.Fatalf("reopened pending settings = %q/%g, want 1800/240", desktop.workspace.LayoutWidthSetting, desktop.workspace.ConfiguredGroupSpacing)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "", canvasProjectionGroupSpacingSetting: "",
		canvasLegacyViewLayoutWidthSetting: "0", canvasLegacyGroupSpacingSetting: "120",
	})

	id := clickNativeArrange(t, desktop, dispatcher, tester)
	outcome, found := desktop.owner.Outcome(id)
	if !found || outcome.Status != commandSucceeded || outcome.Arrange == nil || outcome.Arrange.LayoutWidth != 1800 || outcome.Arrange.GroupSpacing != 240 {
		t.Fatalf("Arrange did not commit pending settings: %#v found=%t", outcome, found)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasViewLayoutWidthSetting: "1800", canvasProjectionGroupSpacingSetting: "240",
		canvasLegacyViewLayoutWidthSetting: "", canvasLegacyGroupSpacingSetting: "",
	})
}

func TestNativeAuthoritativeReloadPreservesActiveLegacySpacingWithoutBaseline(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Legacy spacing without baseline", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	seedNativeRepositorySettings(t, fixture.path, map[string]string{
		canvasModeSetting: string(workspaceToolbarView), arrangeGroupSpacingSetting: "180",
	})
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	assertNativeActiveProjection(t, desktop, 0, 180)

	// Simulate a Settings writer that predates the baseline snapshot. The
	// authoritative reload must keep this repository session's active spacing.
	seedNativeRepositorySettings(t, fixture.path, map[string]string{arrangeGroupSpacingSetting: "240"})
	desktop.runOnUI(func() {
		desktop.modeReconciliationRequired = true
		desktop.modeStatus = "Canvas state is out of sync."
		dispatcher.Invalidate()
	})
	tester.Frame()
	reload := clickNativeCanvasReload(t, desktop, dispatcher, tester)
	if reload.Status != commandSucceeded || desktop.modeReconciliationRequired {
		t.Fatalf("authoritative reload without legacy baseline = %#v; reconciliation=%t", reload, desktop.modeReconciliationRequired)
	}
	assertNativeActiveProjection(t, desktop, 0, 180)
}

func TestNativeWorkspaceLoadsCommittedProjectionAndClearedBaselines(t *testing.T) {
	testCases := []struct {
		name             string
		nativeProjection bool
	}{
		{name: "legacy baselines"},
		{name: "previous native projection", nativeProjection: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Wails projection commit", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
			initial := map[string]string{
				canvasModeSetting:          string(workspaceToolbarView),
				arrangeLayoutWidthSetting:  "1800",
				arrangeGroupSpacingSetting: "180",
			}
			if testCase.nativeProjection {
				initial[canvasViewLayoutWidthSetting] = "1800"
				initial[canvasProjectionGroupSpacingSetting] = "180"
			}
			seedNativeRepositorySettings(t, fixture.path, initial)
			desktop, _, _ := openNativeArrangeJourney(t, fixture.path, 1280, 800)
			assertNativeActiveProjection(t, desktop, 1800, 180)

			settings := &service.SettingsService{}
			for key, value := range map[string]string{
				arrangeLayoutWidthSetting:  "2400",
				arrangeGroupSpacingSetting: "240",
			} {
				if err := settings.Set(fixture.path, key, value); err != nil {
					t.Fatal(err)
				}
			}
			wantBaseline := map[string]string{
				canvasLegacyViewLayoutWidthSetting: "1800",
				canvasLegacyGroupSpacingSetting:    "180",
			}
			if testCase.nativeProjection {
				wantBaseline[canvasLegacyViewLayoutWidthSetting] = ""
				wantBaseline[canvasLegacyGroupSpacingSetting] = ""
			}
			for key, want := range wantBaseline {
				if got, err := settings.Get(fixture.path, key); err != nil || got != want {
					t.Fatalf("Wails pending-setting baseline %s = %q, %v; want %q", key, got, err, want)
				}
			}

			images := &service.ImageService{}
			snapshot, err := images.GetLayoutSnapshot(fixture.path)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Images) == 0 {
				t.Fatal("fixture has no image geometry")
			}
			unchanged := []service.GeometryUpdate{snapshot.Images[0].Geometry}
			if err := images.SetGeometryFromDisplayAtRevisionWithSettings(
				fixture.path,
				snapshot.Revision,
				unchanged,
				unchanged,
				unchanged,
				map[string]string{
					canvasModeSetting:                   string(workspaceToolbarView),
					canvasViewLayoutWidthSetting:        "2400",
					canvasProjectionGroupSpacingSetting: "240",
				},
			); err != nil {
				t.Fatalf("commit Wails projection with unchanged geometry: %v", err)
			}

			loaded, err := LoadWorkspace(desktop.workspace.Repository)
			if err != nil {
				t.Fatalf("load workspace after Wails projection commit: %v", err)
			}
			if loaded.Mode != string(workspaceToolbarView) || loaded.CanvasLayoutWidth != 2400 || loaded.GroupSpacing != 240 {
				t.Fatalf("reopened Wails projection = mode %q width %g spacing %g; want view/2400/240",
					loaded.Mode, loaded.CanvasLayoutWidth, loaded.GroupSpacing)
			}
			for key, want := range map[string]string{
				canvasViewLayoutWidthSetting:        "2400",
				canvasProjectionGroupSpacingSetting: "240",
				canvasLegacyViewLayoutWidthSetting:  "",
				canvasLegacyGroupSpacingSetting:     "",
			} {
				if got, err := settings.Get(fixture.path, key); err != nil || got != want {
					t.Fatalf("committed projection setting %s = %q, %v; want %q", key, got, err, want)
				}
			}
		})
	}
}

func seedNativeRepositorySettings(t *testing.T, path string, values map[string]string) {
	t.Helper()
	repository, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()
	for key, value := range values {
		if err := repository.SetSetting(key, value); err != nil {
			t.Fatalf("seed legacy setting %q: %v", key, err)
		}
	}
}

func selectNativeSetting(
	t *testing.T,
	desktop *Desktop,
	dispatcher *queuedDispatcher,
	tester *ui.Tester,
	label, value string,
	key SettingKey,
) {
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

func assertNativeActiveProjection(t *testing.T, desktop *Desktop, width, spacing float64) {
	t.Helper()
	if desktop.workspace.CanvasLayoutWidth != width || desktop.workspace.GroupSpacing != spacing {
		t.Fatalf("active projection = width %g spacing %g, want %g/%g", desktop.workspace.CanvasLayoutWidth, desktop.workspace.GroupSpacing, width, spacing)
	}
}

func assertNativeProjectionSettings(t *testing.T, settings *service.SettingsService, path string, want map[string]string) {
	t.Helper()
	for key, value := range want {
		got, err := settings.Get(path, key)
		if err != nil || got != value {
			t.Errorf("projection setting %s = %q, %v; want %q", key, got, err, value)
		}
	}
}
