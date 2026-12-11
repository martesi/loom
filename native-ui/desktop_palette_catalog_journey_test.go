package nativeui

import (
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativePaletteCatalogPortsEveryReactActionIdentity(t *testing.T) {
	expected := []string{
		"open-assets", "toggle-assets", "close-assets", "pin-assets", "unpin-assets",
		"open-inspector", "toggle-inspector", "close-inspector", "pin-inspector", "unpin-inspector",
		"toggle-focus-canvas", "show-shortcuts", "open-prompt-library", "open-settings",
		"open-appearance-settings", "show-commands", "rescan-repository", "switch-repository",
		"import-media", "show-all-assets", "show-folders", "assets-gallery-view", "assets-list-view",
		"assets-gallery-smaller", "assets-gallery-larger", "focus-asset-search", "search-assets",
		"fit-all", "fit-selection", "reset-zoom", "zoom-in", "zoom-out", "auto-arrange-active",
		"auto-arrange-selection", "select-all", "select-all-canvas", "clear-selection", "preview-selection",
		"locate-selection", "align-horizontal", "align-vertical", "trash-selection", "archive-selection",
		"unarchive-selection", "find-in-assets", "show-in-folders", "show-in-file-manager", "move-rename-file", "move-file", "add-tag",
		"save-prompt", "restore-from-trash", "compress-selection", "go-to-source", "go-to-derived",
		"remove-selected-relationships", "reverse-relationship", "remove-relationship", "purge-selection",
		"copy-original", "copy-converted", "paste-media", "undo", "redo", "open-canvas", "recent-repositories",
	}
	want := make(map[string]struct{}, len(expected))
	for _, id := range expected {
		want[id] = struct{}{}
	}
	got := paletteCatalogSpecs()
	if len(got) != len(expected) {
		t.Fatalf("native catalog contains %d actions; expected %d", len(got), len(expected))
	}
	seen := make(map[string]struct{}, len(got))
	for _, action := range got {
		if _, exists := want[action.ID]; !exists {
			t.Errorf("unexpected native action ID %q", action.ID)
		}
		if _, duplicate := seen[action.ID]; duplicate {
			t.Errorf("duplicate native action ID %q", action.ID)
		}
		seen[action.ID] = struct{}{}
		if action.Label == "" || action.Description == "" || action.Category == "" || action.Context == "" {
			t.Errorf("action %q is missing display metadata: %+v", action.ID, action)
		}
	}
	if len(seen) != len(want) {
		missing := make([]string, 0)
		for id := range want {
			if _, exists := seen[id]; !exists {
				missing = append(missing, id)
			}
		}
		sort.Strings(missing)
		t.Fatalf("native catalog is missing React action IDs: %v", missing)
	}
	byID := make(map[string]CommandAction, len(got))
	for _, action := range got {
		byID[action.ID] = action
	}
	for id, shortcut := range map[string]string{
		"show-commands": "Mod+K", "toggle-assets": "Mod+B", "toggle-inspector": "Mod+I",
		"auto-arrange-active": "Shift+A", "redo": "Mod+Shift+Z",
	} {
		if byID[id].Shortcut != shortcut {
			t.Errorf("action %q shortcut = %q; want %q", id, byID[id].Shortcut, shortcut)
		}
	}
	if got := byID["remove-selected-relationships"].Shortcuts; len(got) != 2 || got[0] != "Delete" || got[1] != "Backspace" {
		t.Errorf("relationship shortcut alternatives = %v", got)
	}
}

func TestNativePaletteAppliesViewPolicyAndContextAtDispatch(t *testing.T) {
	for _, id := range []string{"auto-arrange-selection", "align-horizontal", "align-vertical", "remove-relationship", "reverse-relationship"} {
		if paletteActionAllowedInMode(id, string(workspaceToolbarView)) {
			t.Errorf("View mode allowed edit-only action %q", id)
		}
		if !paletteActionAllowedInMode(id, string(workspaceToolbarEdit)) {
			t.Errorf("Edit mode rejected action %q", id)
		}
	}
	if !paletteActionAllowedInMode("auto-arrange-active", string(workspaceToolbarView)) {
		t.Fatal("the explicit whole-canvas Arrange exception was rejected in View mode")
	}
	if !paletteActionAllowedInMode("open-assets", string(workspaceToolbarView)) {
		t.Fatal("navigation was rejected in View mode")
	}
	if !paletteActionAllowedInMode("paste-media", string(workspaceToolbarView)) {
		t.Fatal("unplaced clipboard import was rejected in View mode")
	}
	if got := paletteModeDisabledReason("align-horizontal"); got != "Canvas geometry changes are disabled in View mode." {
		t.Fatalf("View geometry reason = %q", got)
	}

	workspace, ids := loadPaletteWorkspace(t, "Context dispatch", []paletteWorkspaceAsset{
		{name: "source.png"}, {name: "derived.png", pairedWith: "source.png"},
	})
	workspace.Mode = string(workspaceToolbarEdit)
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette: CommandPaletteState{Open: true}, selectedID: ids["derived.png"],
	}
	attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("go to source")
	if option, ok := tester.AccessByRole(ui.RoleListItem, "Go to source"); !ok || option.Disabled {
		t.Fatalf("contextual source action is not enabled for the selected derived asset: %#v found=%t texts=%q", option, ok, tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.palette.Open || desktop.selectedID != ids["source.png"] {
		t.Fatalf("Go to source dispatched for the wrong context: open=%t selected=%d; want %d", desktop.palette.Open, desktop.selectedID, ids["source.png"])
	}

	desktop.palette = CommandPaletteState{Open: true}
	tester.Frame()
	tester.Type("import media")
	if option, ok := tester.AccessByRole(ui.RoleListItem, "Import media"); !ok || !option.Disabled {
		t.Fatalf("import without a native picker was not visible and disabled: %#v found=%t", option, ok)
	}
	if !tester.HasText("The native file picker is not ready.") {
		t.Fatalf("missing picker reason is not visible: %q", tester.Texts())
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !desktop.palette.Open || len(desktop.paletteRecentIDs) != 1 || desktop.paletteRecentIDs[0] != "go-to-source" {
		t.Fatalf("disabled import changed dispatch state: open=%t recents=%v", desktop.palette.Open, desktop.paletteRecentIDs)
	}
}

func TestNativePaletteRecentsStaySessionLocalAndBounded(t *testing.T) {
	desktop := &Desktop{}
	for _, id := range []string{"open-assets", "open-canvas", "clear-selection", "fit-all", "go-to-source", "open-settings", "rescan-repository", "show-shortcuts", "show-commands", "search-assets"} {
		desktop.recordPaletteRecentOnUI(id)
	}
	if len(desktop.paletteRecentIDs) != 6 {
		t.Fatalf("session recent count = %d; want six", len(desktop.paletteRecentIDs))
	}
	want := []string{"rescan-repository", "open-settings", "go-to-source", "fit-all", "clear-selection", "open-canvas"}
	for index, id := range want {
		if desktop.paletteRecentIDs[index] != id {
			t.Fatalf("recent IDs = %v; want %v", desktop.paletteRecentIDs, want)
		}
	}
	desktop.recordPaletteRecentOnUI("go-to-source")
	if desktop.paletteRecentIDs[0] != "go-to-source" || len(desktop.paletteRecentIDs) != 6 {
		t.Fatalf("recent deduplication failed: %v", desktop.paletteRecentIDs)
	}
	for _, id := range desktop.paletteRecentIDs {
		if id == "show-commands" || id == "search-assets" || id == "show-shortcuts" {
			t.Fatalf("help/search action was promoted to recent: %v", desktop.paletteRecentIDs)
		}
	}
}
