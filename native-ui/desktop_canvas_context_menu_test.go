package nativeui

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasContextMenuStationaryReleaseAndDismissal(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	host, found := window.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found {
		t.Fatal("Canvas viewport is absent")
	}
	x, y := host.Bounds.X+25, host.Bounds.Y+460
	base := d.workspace.Viewport

	window.PressButton(ui.Point{X: x, Y: y}, 1, 1)
	if d.canvasContextMenu != nil {
		t.Fatal("menu opened before secondary release")
	}
	window.CancelPress()
	assertCanvasMenuClosed(t, d, window)
	if d.workspace.Viewport != base {
		t.Fatal("canceled press changed the camera")
	}

	window.PressButton(ui.Point{X: x, Y: y}, 1, 1)
	window.MoveTo(ui.Point{X: x + 30, Y: y + 20})
	window.MoveTo(ui.Point{X: x, Y: y})
	window.ReleaseButton(ui.Point{X: x, Y: y}, 1)
	assertCanvasMenuClosed(t, d, window)

	window.PressButton(ui.Point{X: x, Y: y}, 1, 1)
	window.MoveTo(ui.Point{X: x + 45, Y: y + 30})
	window.ReleaseButton(ui.Point{X: x + 45, Y: y + 30}, 1)
	assertCanvasMenuClosed(t, d, window)
	if d.workspace.Viewport.X != base.X+45 || d.workspace.Viewport.Y != base.Y+30 {
		t.Fatalf("secondary drag did not pan: before=%+v after=%+v", base, d.workspace.Viewport)
	}

	window.RightClickAt(ui.Point{X: x, Y: y})
	window.Frame()
	popup, ok := window.AccessByRole(ui.RoleMenu, "Canvas context menu")
	if !ok || popup.Bounds.W != 224 || math.Abs(float64(popup.Bounds.X-x)) > 3 || math.Abs(float64(popup.Bounds.Y-y)) > 3 {
		t.Fatalf("pane menu did not open at the pointer: %+v found=%t texts=%q", popup, ok, window.Texts())
	}
	requireCanvasMenuItem(t, window, "Select all")
	requireCanvasMenuItem(t, window, "Auto-arrange Canvas")
	window.Key(0, ui.KeyEscape)
	assertCanvasMenuClosed(t, d, window)
	if !window.Focused("Canvas viewport") {
		t.Fatal("Escape did not return Canvas focus")
	}

	window.RightClickAt(ui.Point{X: x, Y: y})
	requireCanvasMenuItem(t, window, "Show commands")
	window.ClickAt(ui.Point{X: host.Bounds.X + 12, Y: host.Bounds.Y + 16})
	assertCanvasMenuClosed(t, d, window)
	if !window.Focused("Canvas viewport") {
		t.Fatal("outside click did not return Canvas focus")
	}

	window.RightClickAt(ui.Point{X: x, Y: y})
	clickCanvasMenuItem(t, window, "Select all")
	assertCanvasMenuClosed(t, d, window)
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		canvasPointerCard(t, window, fixture, name, true)
	}
}

func TestNativeCanvasContextMenuPassesOutsidePressToCanvas(t *testing.T) {
	for _, mode := range []string{"view", "edit"} {
		t.Run(mode, func(t *testing.T) {
			var d *Desktop
			var window *ui.Tester
			var fixture nativeArrangeFixture
			if mode == "edit" {
				d, _, window, fixture = openCanvasPointerFixture(t)
			} else {
				fixture = seedNativeModeFixture(t, "Outside Canvas menu")
				if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, mode); err != nil {
					t.Fatal(err)
				}
				d, _, window = openNativeArrangeJourney(t, fixture.path, 1440, 960)
			}
			host := mustFind(t, window, "Canvas viewport")
			card := canvasPointerCard(t, window, fixture, "a.png", false)
			x, y := host.X+760, host.Y+470
			cardX, cardY := card.X+card.W/2, card.Y+card.H/2

			window.RightClickAt(ui.Point{X: x, Y: y})
			requireCanvasMenuItem(t, window, "Select all")
			window.RightClickAt(ui.Point{X: cardX, Y: cardY})
			requireCanvasMenuItem(t, window, "Find in Assets")
			if d.canvasContextMenu == nil || d.canvasContextMenu.target.id != fixture.ids["a.png"] {
				t.Fatalf("the next secondary press opened a menu for the wrong card: selected=%d want=%d", d.selectedID, fixture.ids["a.png"])
			}
			window.Key(0, ui.KeyEscape)

			window.RightClickAt(ui.Point{X: x, Y: y})
			requireCanvasMenuItem(t, window, "Select all")
			other := canvasPointerCard(t, window, fixture, "b.png", false)
			window.ClickAt(other.Center())
			assertCanvasMenuClosed(t, d, window)
			canvasPointerCard(t, window, fixture, "b.png", true)
		})
	}
}

func TestNativeCanvasContextShowCommandsOpensFocusedBlankPalette(t *testing.T) {
	d, _, window, _ := openCanvasPointerFixture(t)
	host := mustFind(t, window, "Canvas viewport")
	x, y := host.X+760, host.Y+470
	openFromMenu := func() {
		t.Helper()
		window.RightClickAt(ui.Point{X: x, Y: y})
		clickCanvasMenuItem(t, window, "Show commands")
		assertCanvasMenuClosed(t, d, window)
		if _, shown := window.AccessByRole(ui.RoleDialog, "Command palette"); !shown ||
			!d.palette.Open || d.palette.Query != "" || !window.Focused("Search commands") {
			t.Fatalf("one menu click did not leave a focused blank palette: open=%t query=%q texts=%q",
				d.palette.Open, d.palette.Query, window.Texts())
		}
		if len(d.paletteRecentIDs) != 0 {
			t.Fatalf("the Canvas context menu added a Recent command: %v", d.paletteRecentIDs)
		}
	}

	openFromMenu()
	window.Type("appearance settings")
	window.Frame()
	if item, found := window.AccessByRole(ui.RoleListItem, "Appearance settings"); !found || !item.Selected {
		t.Fatalf("typing after the menu click did not search commands: %+v", item)
	}
	window.ClickAt(ui.Point{X: host.X + 30, Y: host.Y + 250})
	window.Frame()
	if d.palette.Open {
		t.Fatal("a later outside click did not dismiss the palette")
	}

	openFromMenu()
	window.Key(0, ui.KeyEscape)
	window.Frame()
	if d.palette.Open {
		t.Fatal("Escape did not dismiss the palette")
	}
}

func TestNativeCanvasCardContextMenuCapturesTheClickedAsset(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	window.RightClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	requireCanvasMenuItem(t, window, "Archive")
	trash := requireCanvasMenuItem(t, window, "Move to trash")
	archive := requireCanvasMenuItem(t, window, "Archive")
	menu, _ := window.AccessByRole(ui.RoleMenu, "Canvas context menu")
	separator := false
	for _, item := range window.AccessAll() {
		separator = separator || item.Role == ui.RoleSeparator && item.Bounds.Y >= archive.Bounds.Y+archive.Bounds.H &&
			item.Bounds.Y+item.Bounds.H <= trash.Bounds.Y && item.Bounds.X >= menu.Bounds.X &&
			item.Bounds.X+item.Bounds.W <= menu.Bounds.X+menu.Bounds.W
	}
	if !separator {
		t.Fatal("card menu has no separator before the destructive item")
	}
	if d.selectedID != fixture.ids["b.png"] || len(d.selectedCanvasIDs) != 0 {
		t.Fatal("right-click on an unselected card did not replace selection")
	}

	// A selection change while the popup is on screen makes its commands stale.
	d.runOnUI(func() { d.selectCanvasAssetOnUI(fixture.ids["a.png"]) })
	window.Key(0, ui.KeyEnter)
	assertCanvasMenuClosed(t, d, window)
	if d.page != canvasPage || d.selectedID != fixture.ids["a.png"] {
		t.Fatal("old popup intercepted Enter or acted on the new selection")
	}

	window.RightClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	clickCanvasMenuItem(t, window, "Find in Assets")
	assertCanvasMenuClosed(t, d, window)
	id := fixture.ids["b.png"]
	if d.page != canvasPage || d.selectedID != id || !d.drawerAssetsVisibleOnUI() ||
		len(d.canvasDrawers.assetsSelection) != 1 || d.canvasDrawers.assetsSelection[0] != id {
		t.Fatal("menu action did not reveal the captured card in the Assets overlay without leaving Canvas")
	}
}

func TestNativeCanvasContextTrashConfirmsOnlyTheClickedAsset(t *testing.T) {
	d, dispatch, window, fixture := openCanvasPointerFixture(t)
	a := canvasPointerCard(t, window, fixture, "a.png", false)
	b := canvasPointerCard(t, window, fixture, "b.png", false)
	window.ClickAt(ui.Point{X: a.X + a.W/2, Y: a.Y + a.H/2})
	openTrash := func() {
		t.Helper()
		window.RightClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		clickCanvasMenuItem(t, window, "Move to trash")
		if d.trashConfirmation == nil || !window.HasText("Move 1 asset to trash?") {
			t.Fatalf("clicked card has no exact confirmation: %q", window.Texts())
		}
	}
	assertTrashed := func(id int64, want bool) {
		t.Helper()
		row, err := (&service.ImageService{}).GetImage(fixture.path, id)
		if err != nil || row == nil || row.Trashed != want {
			t.Fatalf("expected trashed=%t: %v, %v", want, row, err)
		}
	}
	openTrash()
	clickNativeBatchTrashControl(t, window, "Cancel")
	assertTrashed(fixture.ids["b.png"], false)

	window.Advance(time.Second)
	openTrash()
	clickNativeBatchTrashControl(t, window, "Move to trash")
	awaitTrashLifecycle(t, d, dispatch, window, trashAssetsAction)
	assertTrashed(fixture.ids["a.png"], false)
	assertTrashed(fixture.ids["b.png"], true)
	assertTrashed(fixture.ids["c.png"], false)
	if _, err := os.Stat(filepath.Join(fixture.path, "b.png")); !os.IsNotExist(err) {
		t.Fatalf("confirmed Trash did not move the clicked file: %v", err)
	}
}

func requireCanvasMenuItem(t *testing.T, window *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	item, ok := window.AccessByRole(ui.RoleMenuItem, label)
	if !ok || item.Disabled {
		t.Fatalf("menu item %q is missing or disabled: %+v found=%t texts=%q", label, item, ok, window.Texts())
	}
	return item
}

func clickCanvasMenuItem(t *testing.T, window *ui.Tester, label string) {
	t.Helper()
	item := requireCanvasMenuItem(t, window, label)
	window.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
	window.Frame()
}

func assertCanvasMenuClosed(t *testing.T, d *Desktop, window *ui.Tester) {
	t.Helper()
	window.Frame()
	if _, ok := window.AccessByRole(ui.RoleMenu, "Canvas context menu"); ok || d.canvasContextMenu != nil {
		t.Fatalf("Canvas context menu stayed open: %q", window.Texts())
	}
}
