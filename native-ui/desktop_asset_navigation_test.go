package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeAssetsNavigatorCommands(t *testing.T) {
	repo, images := seedAssetSortAssets(t)
	d, _, tester := openArchivedAssetBrowser(t, repo)
	tester.Resize(float32(680), float32(800))
	tester.Frame()
	host := committedCanvasBounds(t, tester)
	assertRow := func(id int64, name string) {
		t.Helper()
		if _, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, name)); !ok {
			t.Fatalf("missing drawer row %q: %q", name, tester.Texts())
		}
	}
	run := func(id string) {
		t.Helper()
		runWorkspaceCommand(t, d, tester, id)
		if d.page != canvasPage || !d.drawerAssetsVisibleOnUI() || committedCanvasBounds(t, tester) != host {
			t.Fatalf("%s did not retain Canvas and open the Assets drawer", id)
		}
	}
	run("assets-gallery-view")
	if _, ok := tester.AccessByRole(ui.RoleList, "Asset gallery"); !ok {
		t.Fatal("Gallery command did not mount the Gallery")
	}
	run("focus-asset-search")
	input, found := tester.AccessByRole(ui.RoleTextField, "Search Assets")
	if !found || !input.Focused || input.Bounds.W < 96 || input.Bounds.X+input.Bounds.W > 680 {
		t.Fatalf("search command did not focus a usable filter at 680 px: %#v", input)
	}
	tester.Type("OLDEST")
	tester.Frame()
	old, newest := images["oldest.png"], images["newest.png"]
	assertRow(old.ID, "oldest.png")
	if _, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(newest.ID, "newest.png")); ok {
		t.Fatal("Gallery showed an asset excluded by the search")
	}
	closeCatalogDrawer(t, tester)
	tester.Key(ui.Cmd|ui.Shift, ui.Key2)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleRegion, "Asset list"); !ok || d.page != canvasPage || committedCanvasBounds(t, tester) != host {
		t.Fatal("List shortcut did not open the Assets list from Canvas")
	}
	assertRow(old.ID, "oldest.png")
	if _, ok := tester.AccessByRole(ui.RoleButton, assetListItemLabel(newest.ID, "newest.png")); ok {
		t.Fatal("switching to List lost the search filter")
	}
	tester.Key(ui.Cmd|ui.Shift, ui.Key1)
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleList, "Asset gallery"); !ok {
		t.Fatal("Gallery shortcut did not mount the Gallery")
	}
}
