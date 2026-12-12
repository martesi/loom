package nativeui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeAssetListSelectionFollowsVisibleOrderAndScopes(t *testing.T) {
	path, images := seedAssetSortAssets(t)
	for _, name := range []string{"oldest.png", "tie-b.png"} {
		if err := os.Remove(images[name].FilePath); err != nil {
			t.Fatal(err)
		}
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(float32(1400), float32(1100))
	openCatalogDrawer(t, tester)
	// Exercise the real keyboard shortcut without publishing to the OS clipboard.
	clipboard := &fixtureFileClipboard{}
	stage := t.TempDir()
	d.runOnUI(func() {
		d.fileClipboard = clipboard
		d.clipboardStageDir = stage
	})
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	rowClick := func(name string, mods ui.Modifiers) {
		t.Helper()
		tester.Advance(time.Second) // Keep adjacent deliberate clicks separate.
		node := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(images[name].ID, name))
		testerClickAtWith(tester, mods, ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
		tester.Frame()
	}
	assertSelection := func(names ...string) {
		t.Helper()
		var want []int64
		for _, name := range names {
			want = append(want, images[name].ID)
		}
		var got []int64
		got = d.canvasDrawers.assetsSelection
		if !slices.Equal(got, want) || len(d.selectedCanvasIDs) != 0 {
			t.Fatalf("Assets selected IDs = %v, Canvas extras = %v, want Assets %v", got, d.selectedCanvasIDs, want)
		}
		for name, image := range images {
			node, shown := tester.AccessByRole(ui.RoleButton, assetListItemLabel(image.ID, name))
			if shown && node.Checked != slices.Contains(want, image.ID) {
				t.Fatalf("mounted row %s checked = %t, want IDs %v", name, node.Checked, want)
			}
		}
	}
	click("Asset sort")
	click("Name A to Z")
	rowClick("newest.png", 0)
	assertSelection("newest.png")
	rowClick("oldest.png", ui.Ctrl)
	assertSelection("newest.png", "oldest.png")
	rowClick("tie-b.png", ui.Super)
	assertSelection("newest.png", "oldest.png", "tie-b.png")
	rowClick("tie-b.png", ui.Ctrl)
	assertSelection("newest.png", "oldest.png")
	click("Asset sort")
	click("Name Z to A")
	// The toggled-off row remains a visible anchor. Shift wins over Ctrl.
	rowClick("newest.png", ui.Shift|ui.Ctrl)
	assertSelection("tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	if _, found := tester.AccessByRole(ui.RoleButton, "Open image preview"); found {
		t.Fatal("selected details offer a primary-only Preview for multiple Assets")
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("lightbox")
	if _, found := tester.AccessByRole(ui.RoleListItem, "Preview"); found {
		t.Fatal("palette offers a native-only Preview command")
	}
	tester.Key(0, ui.KeyEscape)
	assertSelection("tie-b.png", "tie-a.png", "oldest.png", "newest.png")

	history := countNativeArrangeHistory(t, path)
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.clipboardCopyPending || d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatalf("missing members allowed a partial file mutation or copy: %q", tester.Texts())
	}
	assertSelection("tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("open inspector")
	option, ok := tester.AccessByRole(ui.RoleListItem, "Open Inspector")
	if !ok || option.Disabled {
		t.Fatalf("Open Inspector must support an Assets selection: %+v found=%t", option, ok)
	}
	tester.Key(0, ui.KeyEscape)
	if rows, err := service.ListImagesContext(t.Context(), path, service.LibraryQuery{Status: "active"}); err != nil ||
		len(rows) != len(images) || countNativeArrangeHistory(t, path) != history {
		t.Fatalf("selection or disabled commands wrote repository state: active=%d err=%v", len(rows), err)
	}

	rowClick("newest.png", ui.Ctrl)
	openCatalogFilters(t, tester)
	click("Asset status")
	click("Missing")
	assertSelection("tie-b.png", "oldest.png")
	// A hidden anchor cannot take part in a range. Wails keeps the same
	// mounted anchor if the filter later brings that row back.
	rowClick("oldest.png", ui.Shift)
	assertSelection("oldest.png")
	click("Clear filters")
	rowClick("tie-a.png", ui.Shift)
	assertSelection("tie-a.png", "oldest.png", "newest.png")

	click("Asset status")
	click("Archived")
	assertSelection()
	click("Remove asset state filter: Archived")
	assertSelection()

	rowClick("oldest.png", 0)
	rowClick("tie-b.png", ui.Ctrl)
	click("Collapse Assets shelf")
	if _, open := tester.AccessByRole(ui.RoleRegion, "Assets drawer"); open {
		t.Fatal("Assets shelf remains visible after collapse")
	}
	openCatalogDrawer(t, tester)
	assertSelection("oldest.png", "tie-b.png")
	tester.Advance(time.Second)
	named := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(images["tie-a.png"].ID, "tie-a.png")).Bounds
	for range 2 {
		tester.ClickAt(ui.Point{X: named.X + named.W/2, Y: named.Y + named.H/2})
	}
	tester.Frame()
	if d.lightbox != nil || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID}) {
		t.Fatal("nonfolder double-click opened Lightbox or missed that specific row")
	}
	rowClick("oldest.png", 0)
	rowClick("tie-b.png", ui.Ctrl)
	d.backToRecent()
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.loading }, nil, "return to Recent")
	tester.Frame()
	if len(d.canvasDrawers.assetsSelection) != 0 || d.canvasDrawers.assetsAnchor != 0 {
		t.Fatal("repository departure carried native Assets range selection")
	}
}

func TestNativeDrawerTrashSelectionNeverTargetsOnlyPrimary(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	if err := (&service.ImageService{}).TrashImages(fixture.path, ids); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openArchivedAssetBrowser(t, fixture.path)
	chooseNativeDrawerTrash(t, tester)
	clickDrawerPaletteControl(t, tester, assetListItemLabel(ids[0], "a.png"))
	rightClickNativeDrawerRow(t, tester, ids[0], "a.png")
	for _, label := range []string{"Permanently purge selected assets", "Restore from trash"} {
		if item, found := tester.AccessByRole(ui.RoleMenuItem, label); !found || item.Disabled {
			t.Fatalf("single verified Trash row lost %q: %q", label, tester.Texts())
		}
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	second := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(ids[1], "b.png"))
	testerClickAtWith(tester, ui.Cmd, ui.Point{X: second.Bounds.X + second.Bounds.W/2, Y: second.Bounds.Y + second.Bounds.H/2})
	tester.Frame()
	if !slices.Equal(d.canvasDrawers.assetsSelection, ids) {
		t.Fatalf("Trash fixture did not select two drawer rows: %v", d.canvasDrawers.assetsSelection)
	}
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatalf("Delete submitted a mutation on already trashed rows: %q", tester.Texts())
	}
	for _, action := range []string{purgeAssetsAction, restoreAssetsAction} {
		request := d.drawerAssetLifecycleRequestOnUI(action)
		if request == nil || !slices.Equal(request.ids, ids) {
			t.Fatalf("drawer lifecycle %q did not retain both exact targets: %+v", action, request)
		}
	}
	tester.Key(ui.Shift, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation == nil || !slices.Equal(d.trashConfirmation.request.ids, ids) ||
		!tester.HasText("Permanently delete 2 assets?") {
		t.Fatalf("Purge confirmation did not match both verified Trash rows: %q", tester.Texts())
	}
	clickDrawerPaletteControl(t, tester, "Cancel")
	rows, err := service.ListImagesContext(t.Context(), fixture.path, service.LibraryQuery{Status: "trashed"})
	if err != nil || len(rows) != len(ids) {
		t.Fatalf("multi-selection changed the verified Trash rows: rows=%d err=%v", len(rows), err)
	}
	for _, row := range rows {
		if !slices.Contains(ids, row.ID) {
			t.Fatalf("unexpected Trash row id %d", row.ID)
		}
		if _, err := os.Stat(filepath.Clean(row.FilePath)); err != nil {
			t.Fatalf("selection changed disposable Trash media: %v", err)
		}
	}

	// Retry installs a refreshed catalog independently of selected rows.
	installCatalog := func() {
		t.Helper()
		catalog, err := readAssetLifecycleCatalog(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		d.runOnUI(func() { d.installAssetLifecycleCatalogOnUI(catalog) })
		tester.Frame()
	}
	installCatalog()
	if !slices.Equal(d.canvasDrawers.assetsSelection, ids) || d.canvasDrawers.assetsAnchor != ids[1] {
		t.Fatalf("unchanged lifecycle result discarded mounted Assets selection or anchor: %d %v %d",
			d.selectedID, d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor)
	}
	if err := (&service.ImageService{}).RestoreImages(fixture.path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	installCatalog()
	remaining := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(ids[1], "b.png"))
	if !slices.Equal(d.canvasDrawers.assetsSelection, ids[1:]) || d.canvasDrawers.assetsAnchor != ids[1] || !remaining.Checked {
		t.Fatalf("lifecycle refresh did not retain just the remaining visible selection: %d %v %d row=%+v",
			d.selectedID, d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor, remaining)
	}
}
