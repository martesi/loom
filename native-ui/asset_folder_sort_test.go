package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeFolderVisibleOrderFollowsAssetsSortWithoutReorderingLightbox(t *testing.T) {
	path, assets := seedChronologicalAssetsWithUndated(t, false)
	d, dispatcher, tester := openArchivedAssetBrowser(t, path)
	tester.Resize(float32(1200), float32(900))
	openCatalogDrawer(t, tester)
	open := func() {
		t.Helper()
		clickDrawerPaletteControl(t, tester, "Folders")
		awaitCreateFolderParent(t, d, dispatcher, tester)
	}
	open()
	assertCatalogRowsInOrder(t, tester, "newest.png", "tie-b.png", "tie-a.png", "oldest.png")
	clickDrawerPaletteControl(t, tester, "All Assets")
	clickDrawerPaletteControl(t, tester, "Asset sort")
	clickDrawerPaletteControl(t, tester, "Oldest first")
	open()
	assertCatalogRowsInOrder(t, tester, "oldest.png", "tie-b.png", "tie-a.png", "newest.png")

	clickDrawerPaletteControl(t, tester, "All Assets")
	clickDrawerPaletteControl(t, tester, "Asset sort")
	clickDrawerPaletteControl(t, tester, "Name Z to A")
	open()
	assertCatalogRowsInOrder(t, tester, "tie-b.png", "tie-a.png", "oldest.png", "newest.png")
	anchor := assetListItemLabel(assets["tie-b.png"].ID, "tie-b.png")
	clickDrawerPaletteControl(t, tester, anchor)
	last := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(assets["oldest.png"].ID, "oldest.png"))
	testerClickAtWith(tester, ui.Shift, ui.Point{X: last.Bounds.X + last.Bounds.W/2, Y: last.Bounds.Y + last.Bounds.H/2})
	tester.Frame()
	wantRange := []int64{assets["tie-b.png"].ID, assets["tie-a.png"].ID, assets["oldest.png"].ID}
	if !slices.Equal(d.canvasDrawers.assetsSelection, wantRange) {
		t.Fatalf("range selection %v disagrees with visible order %v", d.canvasDrawers.assetsSelection, wantRange)
	}

	wantDeck := []int64{assets["newest.png"].ID, assets["oldest.png"].ID, assets["tie-a.png"].ID, assets["tie-b.png"].ID}
	if !slices.Equal(d.assetFolder.deck, wantDeck) {
		t.Fatalf("filename carousel order changed under sorting: %v", d.assetFolder.deck)
	}
	label := assetListItemLabel(assets["oldest.png"].ID, "oldest.png")
	clickDrawerPaletteControl(t, tester, label)
	point := requirePageButton(t, tester, d, canvasPage, label).Bounds.Center()
	tester.PressButton(point, 0, 2)
	tester.ReleaseButton(point, 0)
	if d.lightbox == nil || d.lightbox.position.id != assets["oldest.png"].ID {
		t.Fatal("double click missed the asset after changing visible order")
	}
	tester.Key(0, ui.KeyRight)
	tester.Frame()
	if d.lightbox.position.id != assets["tie-a.png"].ID {
		t.Fatal("the carousel followed visible descending rows instead of filename order")
	}
}

func TestFolderVisibleOrderRebuildsAfterSameLengthRename(t *testing.T) {
	folder := assetFolderView{
		rows: []service.LibraryRow{{ID: 1, FileName: "a.png"}, {ID: 2, FileName: "b.png"}},
		deck: []int64{1, 2},
	}
	if actual := folder.visibleOrder(assetsNameAscending); !slices.Equal(actual, []int{0, 1}) {
		t.Fatalf("original visible order = %v", actual)
	}
	folder.rows[0].FileName = "z.png"
	if actual := folder.visibleOrder(assetsNameAscending); !slices.Equal(actual, []int{1, 0}) {
		t.Fatalf("cached order missed the renamed file: %v", actual)
	}
}
