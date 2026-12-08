package nativeui

import (
	"testing"

	"loom/internal/service"
)

func TestNativeModeProjectionUndoRedoRestoresLegacyBaselines(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Native Projection History", nativeThreeComponentModeInput(), nativeArrangeFixtureOptions{})
	seedNativeRepositorySettings(t, fixture.path, map[string]string{
		canvasModeSetting:                  string(workspaceToolbarEdit),
		arrangeLayoutWidthSetting:          "2400",
		arrangeGroupSpacingSetting:         "240",
		canvasLegacyViewLayoutWidthSetting: "1800",
		canvasLegacyGroupSpacingSetting:    "120",
	})
	settings := &service.SettingsService{}
	desktop, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1280, 800)
	if desktop.workspace.Mode != string(workspaceToolbarEdit) || desktop.workspace.GroupSpacing != 120 {
		t.Fatalf("initial native projection = mode %q spacing %g; want edit/120", desktop.workspace.Mode, desktop.workspace.GroupSpacing)
	}
	initialHistory := countNativeArrangeHistory(t, fixture.path)

	viewID := clickNativeCanvasMode(t, desktop, dispatcher, tester, string(workspaceToolbarView))
	if outcome, found := desktop.owner.Outcome(viewID); !found || outcome.Status != commandSucceeded ||
		outcome.Mode == nil || outcome.Mode.LayoutWidth != 2400 || outcome.Mode.GroupSpacing != 240 {
		t.Fatalf("native View projection commit = %#v found=%t; want 2400/240", outcome, found)
	}
	assertNativeActiveProjection(t, desktop, 2400, 240)
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasModeSetting:                   string(workspaceToolbarView),
		canvasViewLayoutWidthSetting:        "2400",
		canvasProjectionGroupSpacingSetting: "240",
		canvasLegacyViewLayoutWidthSetting:  "",
		canvasLegacyGroupSpacingSetting:     "",
	})
	if got := countNativeArrangeHistory(t, fixture.path); got != initialHistory+1 {
		t.Fatalf("projection transition history = %d; want %d", got, initialHistory+1)
	}

	undo := &service.UndoService{}
	if result, err := undo.Undo(fixture.path); err != nil || result == nil || !result.Applied {
		t.Fatalf("undo native projection transition = %#v, %v", result, err)
	}
	loaded, err := LoadWorkspace(desktop.workspace.Repository)
	if err != nil {
		t.Fatalf("reload native workspace after undo: %v", err)
	}
	if loaded.Mode != string(workspaceToolbarView) || loaded.CanvasLayoutWidth != 1800 || loaded.GroupSpacing != 120 {
		t.Fatalf("undone projection = mode %q width %g spacing %g; want view/1800/120",
			loaded.Mode, loaded.CanvasLayoutWidth, loaded.GroupSpacing)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasModeSetting:                   string(workspaceToolbarView),
		canvasViewLayoutWidthSetting:        "",
		canvasProjectionGroupSpacingSetting: "",
		canvasLegacyViewLayoutWidthSetting:  "1800",
		canvasLegacyGroupSpacingSetting:     "120",
	})

	if result, err := undo.Redo(fixture.path); err != nil || result == nil || !result.Applied {
		t.Fatalf("redo native projection transition = %#v, %v", result, err)
	}
	loaded, err = LoadWorkspace(desktop.workspace.Repository)
	if err != nil {
		t.Fatalf("reload native workspace after redo: %v", err)
	}
	if loaded.Mode != string(workspaceToolbarView) || loaded.CanvasLayoutWidth != 2400 || loaded.GroupSpacing != 240 {
		t.Fatalf("redone projection = mode %q width %g spacing %g; want view/2400/240",
			loaded.Mode, loaded.CanvasLayoutWidth, loaded.GroupSpacing)
	}
	assertNativeProjectionSettings(t, settings, fixture.path, map[string]string{
		canvasModeSetting:                   string(workspaceToolbarView),
		canvasViewLayoutWidthSetting:        "2400",
		canvasProjectionGroupSpacingSetting: "240",
		canvasLegacyViewLayoutWidthSetting:  "",
		canvasLegacyGroupSpacingSetting:     "",
	})
}
