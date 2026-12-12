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

func TestCanvasAssetsDrawerOverlaysWithoutMovingCanvasOrDiscoveringFiles(t *testing.T) {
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

	openCanvasAssetsDrawer(tester)
	shelf, shown := tester.AccessByRole(ui.RoleRegion, "Assets drawer")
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
	tester.Press(ui.Point{X: x, Y: y}, 0)
	if d.canvasPointer.scope.workspace != nil {
		t.Fatal("empty shelf area let pointer capture reach the underlying Canvas card")
	}
	tester.Release(ui.Point{X: x, Y: y})
	if d.selectedID != 0 || len(d.canvasDrawers.assetsSelection) != 0 {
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
		testerClickAtWith(tester, mods, ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
		tester.Frame()
	}
	clickRow(order[0], 0)
	clickRow(order[1], ui.Shift)
	if !slices.Equal(d.canvasDrawers.assetsSelection, order[:2]) || d.selectedID != 0 || len(d.selectedAssetIDs) != 0 {
		t.Fatalf("mounted shelf selection leaked across owners: shelf=%v primary=%d assets=%v", d.canvasDrawers.assetsSelection, d.selectedID, d.selectedAssetIDs)
	}
	rowsFromDisk, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "all"})
	if err != nil || slices.ContainsFunc(rowsFromDisk, func(row service.LibraryRow) bool { return filepath.Base(row.FilePath) == filepath.Base(newFile) }) {
		t.Fatalf("opening the shelf registered an unrelated file: %v", err)
	}
	clickShelfControl(t, tester, "Collapse Assets shelf")
	if _, stillShown := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); stillShown || d.canvasDrawers.assetsPlacement != nil {
		t.Fatal("closing did not clear the shelf")
	}
	tester.ClickAt(ui.Point{X: x, Y: y})
	canvasPointerCard(t, tester, fixture, "a.png", true)
	if committedCanvasBounds(t, tester) != host || d.workspace.Viewport != camera || !reflect.DeepEqual(baseline, canvasRelationshipFixtureSnapshot(t, fixture.path)) {
		t.Fatal("shelf open/close changed Canvas bounds, camera, or persistent layout")
	}
}

func TestCanvasAssetsDrawerSurvivesModeChangesAndIsolatesRepositories(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "First Assets repository", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 105, Height: 90},
	}}, nativeArrangeFixtureOptions{})
	other := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "Other Assets repository"))
	for _, path := range []string{fixture.path, other.Path} {
		if err := (&service.SettingsService{}).Set(path, canvasModeSetting, "edit"); err != nil {
			t.Fatal(err)
		}
	}
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960)
	openCanvasAssetsDrawer(tester)
	clickShelfControl(t, tester, assetListItemLabel(fixture.ids["a.png"], "a.png"))
	original := d.canvasDrawers.assetsPlacement
	if original == nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["a.png"]}) {
		t.Fatal("fixture did not select its registered drawer item")
	}
	clickNativeCanvasMode(t, d, dispatcher, tester, "View")
	if !d.drawerAssetsVisibleOnUI() || d.canvasDrawers.assetsPlacement != nil {
		t.Fatal("View did not keep Assets open while removing Edit placement capability")
	}
	clickNativeCanvasMode(t, d, dispatcher, tester, "Edit")
	if d.canvasDrawers.assetsPlacement == nil || d.canvasDrawers.assetsPlacement == original {
		t.Fatal("returning to Edit did not replace the old drag scope")
	}
	openPromptLibraryFromToolbar(t, tester)
	awaitPromptLibraryLoaded(t, d, dispatcher, tester)
	if !d.promptLibrary.open || d.canvasShelfDropScopeOnUI(d.canvasDrawers.assetsPlacement).canvas != nil ||
		!tester.Focused("Search prompts") {
		t.Fatalf("Prompt Library did not prevent background placement: %q", tester.Texts())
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
	if d.drawerAssetsVisibleOnUI() || len(d.canvasDrawers.assetsSelection) != 0 ||
		d.canvasShelfDropScopeOnUI(original).canvas != nil {
		t.Fatal("repository switch kept an old drawer, selection, or drag scope")
	}
	openCanvasAssetsDrawer(tester)
	if row, shown := tester.AccessByRole(ui.RoleButton, assetListItemLabel(1, "portrait.png")); !shown || row.Checked || len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatalf("same numeric ID in switched repository retained drawer selection: row=%+v found=%t", row, shown)
	}
}

func clickShelfControl(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	button, ok := tester.AccessByRole(ui.RoleButton, name)
	if !ok || button.Disabled {
		t.Fatalf("shelf control %q missing or disabled: %q", name, tester.Texts())
	}
	tester.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	tester.Frame()
}
