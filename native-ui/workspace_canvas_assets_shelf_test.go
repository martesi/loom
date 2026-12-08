package nativeui

import (
	"image/color"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestCanvasAssetsShelfOverlaysWithoutMovingCanvasOrDiscoveringFiles(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Canvas shelf", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}, {ID: "c", Width: 100, Height: 90},
	}}, nativeArrangeFixtureOptions{})
	settings, api := &service.SettingsService{}, &service.ImageService{}
	if err := settings.Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	if err := api.SetPosition(fixture.path, fixture.ids["a.png"], 54, 480); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	baseline := canvasRelationshipFixtureSnapshot(t, fixture.path)
	host, camera := committedCanvasBounds(t, tester), d.workspace.Viewport
	newFile := filepath.Join(fixture.path, "Unregistered shelf fixture.png")
	writePNG(t, newFile, color.RGBA{R: 66, G: 70, B: 20, A: 255})

	clickShelfControl(t, tester, "Assets shelf")
	shelf, shown := tester.AccessByRole(ui.RoleRegion, "Canvas Assets shelf")
	if !shown || committedCanvasBounds(t, tester) != host || d.workspace.Viewport != camera {
		t.Fatalf("shelf did not mount over the unchanged Canvas: shown=%t, host=%+v", shown, committedCanvasBounds(t, tester))
	}
	card := canvasPointerCard(t, tester, fixture, "a.png", false)
	x, y := card.X+card.W/2, card.Y+card.H/2
	if x < shelf.Bounds.X || x >= shelf.Bounds.X+shelf.Bounds.W || y < shelf.Bounds.Y || y >= shelf.Bounds.Y+shelf.Bounds.H {
		t.Fatalf("fixture card is not occluded: card=%+v shelf=%+v", card, shelf.Bounds)
	}
	rows := make(map[int64]ui.Rect, len(fixture.ids))
	for name, id := range fixture.ids {
		row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, name))
		if !ok || row.Checked || y < row.Bounds.Y+row.Bounds.H {
			t.Fatalf("fixture needs visible unselected rows and an empty shelf area over the Canvas card: row=%+v found=%t", row, ok)
		}
		rows[id] = row.Bounds
	}
	tester.Press(x, y)
	if d.canvasPointer.scope.workspace != nil {
		t.Fatal("empty shelf area let pointer capture reach the underlying Canvas card")
	}
	tester.Release(x, y)
	if d.selectedID != 0 || len(d.canvasAssetsShelf.selected) != 0 {
		t.Fatal("press in the shelf's empty area changed selection")
	}

	var order []int64
	for id := range rows {
		order = append(order, id)
	}
	slices.SortFunc(order, func(a, b int64) int { return int(rows[a].Y - rows[b].Y) })
	clickRow := func(id int64, mods ui.Modifiers) {
		t.Helper()
		row := rows[id]
		tester.ClickAtWith(mods, row.X+row.W/2, row.Y+row.H/2)
		tester.Frame()
	}
	clickRow(order[0], 0)
	clickRow(order[1], ui.Shift)
	if !slices.Equal(d.canvasAssetsShelf.selected, order[:2]) || d.selectedID != 0 || len(d.selectedAssetIDs) != 0 {
		t.Fatalf("mounted shelf selection leaked across owners: shelf=%v primary=%d assets=%v", d.canvasAssetsShelf.selected, d.selectedID, d.selectedAssetIDs)
	}
	rowsFromDisk, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || slices.ContainsFunc(rowsFromDisk, func(row service.LibraryRow) bool { return filepath.Base(row.FilePath) == filepath.Base(newFile) }) {
		t.Fatalf("opening the shelf registered an unrelated file: %v", err)
	}
	clickShelfControl(t, tester, "Close Assets shelf")
	if _, stillShown := tester.AccessByRole(ui.RoleRegion, "Canvas Assets shelf"); stillShown || d.canvasAssetsShelf != nil {
		t.Fatal("closing did not clear the shelf")
	}
	tester.ClickAt(x, y)
	canvasPointerCard(t, tester, fixture, "a.png", true)
	if committedCanvasBounds(t, tester) != host || d.workspace.Viewport != camera || !reflect.DeepEqual(baseline, canvasRelationshipFixtureSnapshot(t, fixture.path)) {
		t.Fatal("shelf open/close changed Canvas bounds, camera, or persistent layout")
	}
}

func TestCanvasAssetsShelfResetsAcrossPagesModesAndRepositories(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "First shelf repository", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 105, Height: 90},
	}}, nativeArrangeFixtureOptions{})
	other := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Other shelf repository"))
	settings := &service.SettingsService{}
	for _, path := range []string{fixture.path, other.Path} {
		if err := settings.Set(path, canvasModeSetting, "edit"); err != nil {
			t.Fatal(err)
		}
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	assertClosed := func() {
		t.Helper()
		if _, shown := tester.AccessByRole(ui.RoleRegion, "Canvas Assets shelf"); shown || d.canvasAssetsShelf != nil {
			t.Fatalf("shelf survived a scope change: page=%v mode=%q", d.page, d.workspace.Mode)
		}
	}
	openWithSelection := func() {
		t.Helper()
		clickShelfControl(t, tester, "Assets shelf")
		clickShelfControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
		if len(d.canvasAssetsShelf.selected) != 1 {
			t.Fatal("fixture did not select its registered shelf row")
		}
	}
	staleOpen := d.toggleCanvasAssetsShelfActionOnUI()
	openWithSelection()
	staleClose := d.toggleCanvasAssetsShelfActionOnUI()
	clickShelfControl(t, tester, "Close Assets shelf")
	openWithSelection()
	replacement := d.canvasAssetsShelf
	d.runOnUI(staleClose)
	if d.canvasAssetsShelf != replacement {
		t.Fatal("captured toggle closed a replacement shelf")
	}
	clickShelfControl(t, tester, "Close Assets shelf")
	d.runOnUI(staleOpen)
	assertClosed()
	openWithSelection()
	clickShelfControl(t, tester, "Assets")
	assertClosed()
	clickShelfControl(t, tester, "Canvas")
	assertClosed()
	beforePageChange := d.toggleCanvasAssetsShelfActionOnUI()
	clickShelfControl(t, tester, "Assets")
	clickShelfControl(t, tester, "Canvas")
	d.runOnUI(beforePageChange)
	assertClosed()
	openWithSelection()
	clickNativeCanvasMode(t, d, dispatcher, tester, "View")
	assertClosed()
	if _, shown := tester.AccessByRole(ui.RoleButton, "Assets shelf"); shown {
		t.Fatal("View published an Edit-only shelf control")
	}
	clickNativeCanvasMode(t, d, dispatcher, tester, "Edit")
	openWithSelection()
	oldShelf, oldToggle := d.canvasAssetsShelfViewOnUI(), d.toggleCanvasAssetsShelfActionOnUI()
	current := d.canvasAssetsShelf
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, d, dispatcher, tester)
	d.runOnUI(func() { oldToggle(); oldShelf.click(fixture.ids["a.png"], ui.Ctrl); oldShelf.close() })
	if !d.promptLibrary.open || d.canvasAssetsShelf != current || !slices.Equal(current.selected, []int64{fixture.ids["a.png"]}) ||
		!tester.Focused("Search prompts") {
		t.Fatal("captured shelf input changed selection, focus, or visibility behind the mounted Prompt Library")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if err := tester.Click("Switch repository"); err != nil {
		t.Fatal(err)
	}
	var option string
	for _, item := range tester.AccessAll() {
		if item.Role == ui.RoleMenuItem && strings.Contains(item.Name, other.Name) {
			option = item.Name
			break
		}
	}
	if option == "" {
		t.Fatalf("missing other repository in actual switch menu: %q", tester.Texts())
	}
	if err := tester.Click(option); err != nil {
		t.Fatal(err)
	}
	awaitDesktopLoad(t, d, dispatcher)
	tester.Frame()
	assertRepositoryPathSameFile(t, other.Path, d.workspace.Repository.Path)
	assertClosed()
	clickShelfControl(t, tester, "Canvas")
	clickShelfControl(t, tester, "Assets shelf")
	if row, shown := tester.AccessByRole(ui.RoleButton, assetListItemLabel(1, "portrait.png")); !shown || row.Checked || len(d.canvasAssetsShelf.selected) != 0 {
		t.Fatalf("same numeric ID in switched repository retained shelf selection: row=%+v found=%t", row, shown)
	}
	d.runOnUI(func() { oldShelf.click(1, 0); oldShelf.close() })
	tester.Frame()
	if d.canvasAssetsShelf == nil || len(d.canvasAssetsShelf.selected) != 0 {
		t.Fatal("captured prior shelf callbacks changed the new repository")
	}
}

func clickShelfControl(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	button, ok := tester.AccessByRole(ui.RoleButton, name)
	if !ok || button.Disabled {
		t.Fatalf("shelf control %q missing or disabled: %q", name, tester.Texts())
	}
	tester.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	tester.Frame()
}
