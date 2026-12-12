package nativeui

import (
	"image"
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAssetContextMenuGroupsAvailabilityDangerAndCallbacks(t *testing.T) {
	var archived, deleted, trashed int
	actions := []ContextMenuAction{
		{ID: "rename", Label: "Rename…", Group: "file", Enabled: true},
		{ID: "archive", Label: "Archive", Group: "state", Enabled: true, Run: func() { archived++ }},
		{ID: "trash", Label: "Move to trash", Group: "state", Enabled: false, Dangerous: true, Run: func() { trashed++ }},
		{ID: "delete", Label: "Delete permanently", Group: "destructive", Enabled: true, Dangerous: true, Run: func() { deleted++ }},
	}
	theme := ui.LightTheme()
	theme.Danger = s.RGB(8, 220, 35)
	tester := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(theme)
		ui.Button("asset.png").PopoverMenu(AssetContextMenu(actions))
	}, float32(480), float32(320))

	if err := tester.RightClick("asset.png"); err != nil {
		t.Fatal(err)
	}
	want := []string{"Rename…", "-", "Archive", "Move to trash", "-", "Delete permanently"}
	if got := mountedContextMenu(tester); !slices.Equal(got, want) {
		t.Fatalf("menu groups = %q, want %q", got, want)
	}
	deleteBounds, ok := tester.Find("Delete permanently")
	if !ok {
		t.Fatal("danger action was not rendered")
	}
	if !containsThemeDanger(tester.Image(), deleteBounds, theme.Danger) {
		t.Fatal("danger action did not use the configured theme danger color")
	}
	writeScreenshot(t, "asset-context-menu-danger-theme", tester.Image())
	if err := tester.Click("Archive"); err != nil {
		t.Fatal(err)
	}
	if archived != 1 || deleted != 0 || trashed != 0 {
		t.Fatalf("callbacks archive=%d delete=%d trash=%d, want 1, 0, 0", archived, deleted, trashed)
	}

	if err := tester.RightClick("asset.png"); err != nil {
		t.Fatal(err)
	}
	if disabled, ok := tester.AccessByRole(ui.RoleMenuItem, "Move to trash"); !ok || !disabled.Disabled {
		t.Fatal("unavailable dangerous action does not expose disabled state")
	}
	_ = tester.Click("Move to trash")
	tester.Frame()
	if trashed != 0 {
		t.Fatalf("disabled action callback ran %d times", trashed)
	}
	if err := tester.Click("Delete permanently"); err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("danger action callback ran %d times, want 1", deleted)
	}
}

func TestCanvasContextMenuKeyboardFocusDismissalAndSelection(t *testing.T) {
	selected := 0
	actions := []ContextMenuAction{{
		ID: "select-all", Label: "Select all", Group: "selection", Enabled: true,
		Run: func() { selected++ },
	}}
	tester := ui.NewTester(func() {
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Button("canvas").PopoverMenu(CanvasContextMenu(actions))
			ui.Button("outside")
		})
	}, float32(480), float32(320))

	if err := tester.Click("canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyContextMenu)
	if !tester.Focused("Select all") {
		t.Fatal("keyboard menu opening did not focus its first action")
	}
	tester.Key(0, ui.KeyEnter)
	if selected != 1 || !tester.Focused("canvas") {
		t.Fatalf("keyboard selection count=%d, focus restored=%v", selected, tester.Focused("canvas"))
	}

	if err := tester.RightClick("canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEscape)
	if got := mountedContextMenu(tester); len(got) != 0 {
		t.Fatalf("Escape left menu open: %q", got)
	}
	if err := tester.RightClick("canvas"); err != nil {
		t.Fatal(err)
	}
	tester.Click("outside")
	if got := mountedContextMenu(tester); len(got) != 0 {
		t.Fatalf("outside pointer left menu open: %q", got)
	}
}

func TestContextMenuPresentationIsPerElementInEitherRenderOrder(t *testing.T) {
	assetActions := []ContextMenuAction{{ID: "asset-action", Label: "Asset action", Enabled: true}}
	for _, assetFirst := range []bool{true, false} {
		tester := ui.NewTester(func() {
			c := ui.Current()
			c.SetMenuPresentation(ui.SystemMenus)
			assetMenu := func() {
				ui.Button("asset").PopoverMenu(AssetContextMenu(assetActions))
			}
			otherMenu := func() {
				ui.Button("other").ContextMenu(func(menu *ui.Menu) { menu.Item("System menu item") })
			}
			ui.Column().Children(func() {
				if assetFirst {
					assetMenu()
					otherMenu()
					return
				}
				otherMenu()
				assetMenu()
			})
		}, float32(480), float32(320))

		if err := tester.RightClick("other"); err != nil {
			t.Fatal(err)
		}
		if got := tester.Menu(); !slices.Equal(got, []string{"System menu item"}) {
			t.Fatalf("assetFirst=%v: unrelated menu = %q, want system menu item", assetFirst, got)
		}
		if tester.HasText("System menu item") {
			t.Fatalf("assetFirst=%v: unrelated system menu was drawn in the window", assetFirst)
		}
		tester.CloseMenu()
		if err := tester.RightClick("asset"); err != nil {
			t.Fatal(err)
		}
		if got := mountedContextMenu(tester); !slices.Equal(got, []string{"Asset action"}) || !tester.HasText("Asset action") {
			t.Fatalf("assetFirst=%v: themed asset menu = %q", assetFirst, got)
		}
	}
}

func TestContextMenuRejectsEmptyAndDuplicateIDs(t *testing.T) {
	for _, test := range []struct {
		name    string
		actions []ContextMenuAction
		want    string
	}{
		{name: "empty", actions: []ContextMenuAction{{Label: "No ID"}}, want: "empty ID"},
		{name: "duplicate", actions: []ContextMenuAction{{ID: "same", Label: "One"}, {ID: "same", Label: "Two"}}, want: `ID "same" is duplicated`},
	} {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if got := recover(); got == nil || !containsText(got, test.want) {
					t.Fatalf("panic = %v, want text %q", got, test.want)
				}
			}()
			_ = AssetContextMenu(test.actions)
		})
	}
}

func TestAssetContextMenuSnapshotsActionsBeforeValidation(t *testing.T) {
	for _, mutation := range []struct {
		name string
		edit func([]ContextMenuAction)
	}{
		{
			name: "duplicate ID",
			edit: func(actions []ContextMenuAction) {
				actions[1].ID = actions[0].ID
			},
		},
		{
			name: "empty ID",
			edit: func(actions []ContextMenuAction) {
				actions[1].ID = ""
			},
		},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			firstCalls, secondCalls, mutatedCallbackCalls := 0, 0, 0
			actions := []ContextMenuAction{
				{ID: "first", Label: "First", Group: "one", Enabled: true, Run: func() { firstCalls++ }},
				{ID: "second", Label: "Second", Group: "two", Enabled: true, Run: func() { secondCalls++ }},
			}
			buildMenu := AssetContextMenu(actions)
			mutation.edit(actions)
			actions[1].Label = "Mutated label"
			actions[1].Group = "one"
			actions[1].Enabled = false
			actions[1].Run = func() { mutatedCallbackCalls++ }

			tester := ui.NewTester(func() {
				ui.Button("asset").PopoverMenu(buildMenu)
			}, float32(480), float32(320))
			if err := tester.RightClick("asset"); err != nil {
				t.Fatal(err)
			}
			want := []string{"First", "-", "Second"}
			if got := mountedContextMenu(tester); !slices.Equal(got, want) {
				t.Fatalf("menu after caller mutation = %q, want %q", got, want)
			}
			if err := tester.Click("Second"); err != nil {
				t.Fatal(err)
			}
			if firstCalls != 0 || secondCalls != 1 || mutatedCallbackCalls != 0 {
				t.Fatalf("callbacks first=%d second=%d mutated=%d, want 0, 1, 0", firstCalls, secondCalls, mutatedCallbackCalls)
			}
		})
	}
}

// Tester.Menu reads the system menus. The themed popover is an accessible
// subtree in the window, with real pointer targets and separators.
func mountedContextMenu(tester *ui.Tester) []string {
	var labels []string
	for _, node := range tester.AccessAll() {
		switch node.Role {
		case ui.RoleMenuItem:
			labels = append(labels, node.Name)
		case ui.RoleSeparator:
			labels = append(labels, "-")
		}
	}
	return labels
}

func containsThemeDanger(img *image.RGBA, bounds ui.Rect, danger s.Color) bool {
	for y := max(0, int(bounds.Y)); y < min(img.Bounds().Dy(), int(bounds.Y+bounds.H)); y++ {
		for x := max(0, int(bounds.X)); x < min(img.Bounds().Dx(), int(bounds.X+bounds.W)); x++ {
			pixel := img.RGBAAt(x, y)
			if absInt(int(pixel.R)-int(danger.R)) <= 3 &&
				absInt(int(pixel.G)-int(danger.G)) <= 3 &&
				absInt(int(pixel.B)-int(danger.B)) <= 3 {
				return true
			}
		}
	}
	return false
}

func containsText(value any, want string) bool {
	text, ok := value.(string)
	return ok && strings.Contains(text, want)
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
