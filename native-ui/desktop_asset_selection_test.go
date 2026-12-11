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
	tester.SetSize(1400, 1100)
	tester.Frame()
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
		node := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(images[name].ID, name))
		tester.ClickAtWith(mods, node.Bounds.X+node.Bounds.W/2, node.Bounds.Y+node.Bounds.H/2)
		tester.Frame()
	}
	assertSelection := func(names ...string) {
		t.Helper()
		var want []int64
		for _, name := range names {
			want = append(want, images[name].ID)
		}
		var got []int64
		if d.selectedID > 0 {
			got = append([]int64{d.selectedID}, d.selectedAssetIDs...)
		}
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
	detailsPreview := requirePageButton(t, tester, d, assetsPage, "Open image preview").Bounds
	click("Open image preview")
	if d.lightbox == nil || d.lightbox.position.id != images["newest.png"].ID {
		t.Fatal("single-row details Preview did not open the selected image")
	}
	click("Close preview")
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
	tester.ClickAt(detailsPreview.X+detailsPreview.W/2, detailsPreview.Y+detailsPreview.H/2)
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("lightbox")
	previewOption, found := tester.AccessByRole(ui.RoleListItem, "Preview")
	if !found || !previewOption.Disabled {
		t.Fatalf("generic palette Preview for multiple Assets: %+v found=%t", previewOption, found)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.lightbox != nil {
		t.Fatal("details or disabled palette Preview opened a primary-only lightbox")
	}
	tester.Key(0, ui.KeyEscape)
	assertSelection("tie-b.png", "tie-a.png", "oldest.png", "newest.png")

	history := countNativeArrangeHistory(t, path)
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.clipboardCopyPending || d.trashConfirmation == nil || d.assetLifecycleCommandID != 0 ||
		len(d.trashConfirmation.request.batchTargets) != 4 || !tester.HasText("Move 4 assets to trash?") {
		t.Fatalf("multi-selection offered a partial mutation, partial copy, or no confirmation: %q", tester.Texts())
	}
	click("Cancel")
	assertSelection("tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	if !tester.HasText("Edit metadata") {
		t.Fatal("details did not offer metadata editing for the Assets selection")
	}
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
	click("Source availability")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertSelection("tie-b.png", "oldest.png")
	// A hidden anchor cannot take part in a range. Wails keeps the same
	// mounted anchor if the filter later brings that row back.
	rowClick("oldest.png", ui.Shift)
	assertSelection("oldest.png")
	click("Clear asset filters")
	rowClick("tie-a.png", ui.Shift)
	assertSelection("tie-a.png", "oldest.png", "newest.png")

	stale := d.clickAssetListRowActionOnUI()
	click("Asset status")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertSelection()
	click("Asset status")
	tester.Key(0, ui.KeyHome)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	d.runOnUI(func() { stale(images["tie-b.png"].ID, ui.Ctrl) })
	assertSelection()

	rowClick("oldest.png", 0)
	rowClick("tie-b.png", ui.Ctrl)
	click("Canvas")
	click("Assets")
	if len(d.selectedAssetIDs) != 0 || d.assetSelectionAnchor != 0 {
		t.Fatal("page switch carried native Assets range selection")
	}
	rowClick("oldest.png", 0)
	rowClick("tie-b.png", ui.Ctrl)
	tester.Advance(time.Second)
	named := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(images["tie-a.png"].ID, "tie-a.png")).Bounds
	for range 2 {
		tester.ClickAt(named.X+named.W/2, named.Y+named.H/2)
	}
	tester.Frame()
	if d.lightbox == nil || d.lightbox.position.id != images["tie-a.png"].ID {
		t.Fatal("named Assets double-click did not open that specific row")
	}
	click("Close preview")
	rowClick("oldest.png", 0)
	rowClick("tie-b.png", ui.Ctrl)
	click("Recent")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.loading }, nil, "return to Recent")
	if len(d.selectedAssetIDs) != 0 || d.assetSelectionAnchor != 0 {
		t.Fatal("repository departure carried native Assets range selection")
	}
}

func TestNativeAssetListMultiSelectionDoesNotPurgeOrRestorePrimary(t *testing.T) {
	fixture := seedNativeArchiveFixture(t)
	ids := []int64{fixture.ids["a.png"], fixture.ids["b.png"]}
	if err := (&service.ImageService{}).TrashImages(fixture.path, ids); err != nil {
		t.Fatal(err)
	}
	d, _, tester := openArchivedAssetBrowser(t, fixture.path)
	if err := tester.Click("Asset status"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnd)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	clickAssetListItem(t, tester, d, ids[0], "a.png")
	if !tester.HasText("Permanently delete…") || !tester.HasText("Restore from trash") {
		t.Fatalf("single Trash row lost its existing actions: %q", tester.Texts())
	}
	second := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(ids[1], "b.png"))
	tester.ClickAtWith(ui.Cmd, second.Bounds.X+second.Bounds.W/2, second.Bounds.Y+second.Bounds.H/2)
	tester.Frame()
	if d.selectedID != ids[0] || !slices.Equal(d.selectedAssetIDs, ids[1:]) {
		t.Fatalf("Trash fixture did not select two mounted rows: primary=%d extras=%v", d.selectedID, d.selectedAssetIDs)
	}
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 ||
		tester.HasText("Permanently delete…") || tester.HasText("Restore from trash") {
		t.Fatalf("new two-row selection exposed a partial Trash mutation: %q", tester.Texts())
	}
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
	if d.selectedID != ids[0] || !slices.Equal(d.selectedAssetIDs, ids[1:]) || d.assetSelectionAnchor != ids[1] {
		t.Fatalf("unchanged lifecycle result discarded mounted Assets selection or anchor: %d %v %d",
			d.selectedID, d.selectedAssetIDs, d.assetSelectionAnchor)
	}
	if err := (&service.ImageService{}).RestoreImages(fixture.path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	installCatalog()
	remaining := requirePageButton(t, tester, d, assetsPage, assetListItemLabel(ids[1], "b.png"))
	if d.selectedID != ids[1] || len(d.selectedAssetIDs) != 0 || d.assetSelectionAnchor != ids[1] || !remaining.Checked {
		t.Fatalf("lifecycle refresh did not retain just the remaining visible selection: %d %v %d row=%+v",
			d.selectedID, d.selectedAssetIDs, d.assetSelectionAnchor, remaining)
	}
}
