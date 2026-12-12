package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativeSelectAllTargetsOnlyVisibleAssets(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	d, _, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(float32(1200), float32(950))
	tester.Frame()
	openCatalogDrawer(t, tester)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}

	click("Search Assets")
	tester.Type("tie")
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	if !tester.Focused("Search Assets") || d.selectedID != 0 || len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatal("Select All escaped the focused search field")
	}
	tester.Type("tie")
	tester.Frame()
	if d.assetSearch != "tie" {
		t.Fatalf("search text was not selected: %q", d.assetSearch)
	}

	want := []int64{images["tie-a.png"].ID, images["tie-b.png"].ID}
	slices.Sort(want)
	assertSelection := func() {
		t.Helper()
		ids := slices.Clone(d.canvasDrawers.assetsSelection)
		slices.Sort(ids)
		if !slices.Equal(ids, want) || len(d.selectedCanvasIDs) != 0 || d.selectedID != 0 || d.page != canvasPage {
			t.Fatalf("selected %v, want only filtered Assets %v", ids, want)
		}
		for _, name := range []string{"tie-a.png", "tie-b.png"} {
			row, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(images[name].ID, name))
			if !ok || !row.Checked {
				t.Fatalf("selected asset %q was not marked in Assets", name)
			}
		}
	}

	// Typing into the mounted drawer establishes Assets ownership even before
	// any row is clicked. Opening the palette must not hand it back to Canvas.
	openPaletteCommand(t, tester, "Select all in active surface")
	assertSelection()

	asset := assetListItemLabel(images["tie-a.png"].ID, "tie-a.png")
	click(asset)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	assertSelection()

	click(assetListItemLabel(images["tie-b.png"].ID, "tie-b.png"))
	click("Show commands")
	tester.Type("Select all in active surface")
	tester.Frame()
	option, ok := tester.AccessByRole(ui.RoleListItem, "Select all in active surface")
	if !ok || option.Disabled {
		t.Fatalf("Select All command is not available: %#v, found=%t", option, ok)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertSelection()

	click("Asset gallery view")
	gallery, ok := tester.AccessByRole(ui.RoleList, "Asset gallery")
	if !ok {
		t.Fatalf("Gallery not mounted: %q", tester.Texts())
	}
	row, visible := tester.AccessByRole(ui.RoleButton, asset)
	if !visible || row.Bounds.W <= 0 || row.Bounds.H <= 0 || !rectContainedBy(row.Bounds, gallery.Bounds) {
		t.Fatalf("Gallery card is not visible inside its scroller: row=%+v gallery=%+v", row.Bounds, gallery.Bounds)
	}
	// Click the visible portion of the clipped card, not the virtual row's
	// center, which can be below the gallery's scroll window.
	tester.ClickAt(row.Bounds.Center())
	tester.Frame()
	if d.selectedID != 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID}) {
		t.Fatalf("Gallery card selection = Canvas %d, Assets %v", d.selectedID, d.canvasDrawers.assetsSelection)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	assertSelection()
	click("Search Assets")
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("no matching asset")
	tester.Frame()
	click("Show commands")
	tester.Type("Select all in active surface")
	tester.Frame()
	option, ok = tester.AccessByRole(ui.RoleListItem, "Select all in active surface")
	if !ok || option.Disabled {
		t.Fatal("Select All should remain visible when Canvas has items")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.selectedID != 0 || len(d.selectedCanvasIDs) != 0 || len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatalf("empty Assets search selected a Canvas item or a hidden asset: Canvas=%d/%v Assets=%v",
			d.selectedID, d.selectedCanvasIDs, d.canvasDrawers.assetsSelection)
	}
}

func TestNativeSelectAllTargetsPlacedCanvasItems(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Select all Canvas", chronolayout.Input{Nodes: []chronolayout.Node{
		{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}, {ID: "c", Width: 100, Height: 90},
	}}, nativeArrangeFixtureOptions{})
	if err := (&service.SettingsService{}).Set(fixture.path, canvasModeSetting, "edit"); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1000, 740)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	got := append([]int64{d.selectedID}, d.selectedCanvasIDs...)
	slices.Sort(got)
	want := []int64{fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]}
	slices.Sort(want)
	if !slices.Equal(got, want) || len(d.selectedAssetIDs) != 0 {
		t.Fatalf("selected Canvas items = %v, want %v", got, want)
	}
}

func TestNativeAssetBackspaceUsesExistingTrashConfirmation(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	d, _, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(float32(1200), float32(950))
	tester.Frame()
	openCatalogDrawer(t, tester)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	name, id := "newest.png", images["newest.png"].ID
	click(assetListItemLabel(id, name))
	click("Search Assets")
	tester.Type("newest")
	tester.Frame()
	tester.Key(0, ui.KeyBackspace)
	tester.Frame()
	if d.assetSearch != "newes" || d.trashConfirmation != nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) || d.selectedID != 0 {
		t.Fatalf("Backspace changed the selection or skipped text editing: query=%q, Canvas=%d, Assets=%v, trash=%t",
			d.assetSearch, d.selectedID, d.canvasDrawers.assetsSelection, d.trashConfirmation != nil)
	}

	// Move focus off the search field without changing the filtered asset.
	click("Asset list view")
	tester.Key(0, ui.KeyBackspace)
	tester.Frame()
	if d.trashConfirmation == nil || !slices.Equal(d.trashConfirmation.request.ids, []int64{id}) ||
		!tester.HasText("Move 1 asset to trash?") {
		t.Fatalf("Backspace did not open the existing Trash confirmation: %q", tester.Texts())
	}
	click("Cancel")
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("canceling Backspace unexpectedly started a Trash operation")
	}
}
