package nativeui

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeWorkspaceOpensSettingsFromRepositoryMenuPaletteAndShortcut(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	open := func() {
		t.Helper()
		awaitSettingsLoad(t, d, tester, dispatcher)
		if _, found := tester.AccessByRole(ui.RoleDialog, "Settings"); !found ||
			!tester.HasText("Appearance") || (!tester.Focused("Close settings") && !tester.Focused("Keyboard Shortcuts")) {
			t.Fatalf("Settings did not mount with focus: %q", tester.Texts())
		}
	}
	dismiss := func(focus string) {
		t.Helper()
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if _, shown := tester.AccessByRole(ui.RoleDialog, "Settings"); shown || !tester.Focused(focus) {
			t.Fatalf("Escape did not close Settings and restore %q: %q", focus, tester.Texts())
		}
	}

	click("Repository actions")
	if menu, ok := tester.AccessByRole(ui.RoleMenuItem, "Settings…"); !ok || menu.Disabled {
		t.Fatal("the mounted Repository menu did not enable Settings")
	}
	click("Settings…")
	open()
	dismiss("Repository actions")

	openPaletteCommand(t, tester, "open settings")
	open()
	dismiss("Show commands")

	a := canvasPointerCard(t, tester, fixture, "a.png", false)
	tester.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	if !tester.Focused(canvasAssetLabel(fixture.ids["a.png"], "a.png")) || d.selectedID != fixture.ids["a.png"] {
		t.Fatalf("fixture did not focus the selected Canvas card (selected ID %d)", d.selectedID)
	}
	before := canvasRelationshipFixtureSnapshot(t, fixture.path)
	camera := d.workspace.Viewport
	history := countNativeArrangeHistory(t, fixture.path)
	tester.Key(ui.Cmd, ui.KeyComma)
	open()
	click("Repository")
	tester.KeyRepeat(ui.Cmd, ui.KeyComma)
	tester.Frame()
	if d.settingsState.ActiveTab != settingsTabRepository {
		t.Fatal("holding the shortcut restarted open Settings")
	}
	dismiss("Canvas viewport")
	if d.selectedID != fixture.ids["a.png"] || d.workspace.Viewport != camera ||
		!reflect.DeepEqual(before, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
		history != countNativeArrangeHistory(t, fixture.path) {
		t.Fatal("opening and closing Settings changed Canvas state or history")
	}
}

func TestNativeSettingsShortcutYieldsToMountedPromptLibraryAndCanvasCapture(t *testing.T) {
	d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	x, y := card.X+card.W/2, card.Y+card.H/2
	tester.Press(ui.Point{X: x, Y: y}, 0)
	if d.canvasPointer.scope.workspace == nil {
		t.Fatal("fixture did not capture the Canvas press")
	}
	tester.Key(ui.Cmd, ui.KeyComma)
	if d.settingsOpen || d.canvasPointer.scope.workspace == nil {
		t.Fatal("Settings interrupted the active Canvas pointer")
	}
	tester.Release(ui.Point{X: x, Y: y})
	tester.Frame()
	if d.selectedID != fixture.ids["a.png"] || !tester.Focused(canvasAssetLabel(fixture.ids["a.png"], "a.png")) {
		t.Fatalf("release did not finish the original Canvas click (selected ID %d)", d.selectedID)
	}

	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, d, dispatcher, tester)
	if !tester.Focused("Search prompts") {
		t.Fatal("fixture did not focus the Prompt Library search")
	}
	session := d.promptLibrary.session
	tester.Key(ui.Cmd, ui.KeyComma)
	tester.Frame()
	if d.settingsOpen || !d.promptLibrary.open || d.promptLibrary.session != session ||
		!tester.Focused("Search prompts") {
		t.Fatal("Settings took ownership from the Prompt Library")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.promptLibrary.open || d.settingsOpen {
		t.Fatal("Escape did not close only the Prompt Library")
	}
}

func TestNativeCanvasRepositoryMenuAlignsToTrigger(t *testing.T) {
	_, _, tester, _ := openCanvasPointerFixture(t)
	for _, width := range []float32{680, 1200} {
		tester.Resize(width, 480)
		tester.Frame()
		trigger, ok := tester.AccessNamed("Repository actions")
		if !ok {
			t.Fatal("Repository actions is missing")
		}
		if err := tester.Click("Repository actions"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		for _, label := range []string{"Settings…", "Prompt library…", "Import media"} {
			row, ok := tester.AccessByRole(ui.RoleMenuItem, label)
			if !ok || row.Bounds.W < 160 || row.Bounds.H != 32 {
				t.Fatalf("%s at width %v: expected a 32 px row in the wide menu, got %+v", label, width, row.Bounds)
			}
			inset := trigger.Bounds.X + trigger.Bounds.W - row.Bounds.X - row.Bounds.W
			if inset < 5 || inset > 8 {
				t.Fatalf("%s at width %v: row ends %v px from the button edge", label, width, inset)
			}
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if _, visible := tester.AccessByRole(ui.RoleMenuItem, "Settings…"); visible || !tester.Focused("Repository actions") {
			t.Fatal("Escape did not dismiss the menu and return focus")
		}
	}
}
