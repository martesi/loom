package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDesktopThreeTaggedPaletteAssetsFitViewport(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Tagged palette", []paletteWorkspaceAsset{
		{name: "first.png", tags: []string{"tag-one"}},
		{name: "second.png", tags: []string{"tag-two"}},
		{name: "third.png", tags: []string{"tag-three"}},
	})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assets := append([]PaletteAsset(nil), desktop.paletteAssetSearch.assets...)
	if len(assets) != 3 {
		t.Fatalf("palette search assets = %d; want 3", len(assets))
	}
	assertPaletteAssetsInsideViewport(t, tester, assets)
}

func TestDesktopActivePaletteResultViewportResets(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Scrollable palette", []paletteWorkspaceAsset{
		{name: "first.png"}, {name: "second.png"}, {name: "third.png"},
		{name: "fourth.png"}, {name: "fifth.png"}, {name: "sixth.png"},
		{name: "seventh.png"}, {name: "eighth.png"},
	})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assets := append([]PaletteAsset(nil), desktop.paletteAssetSearch.assets...)
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])

	for range len(assets) - 1 {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	if desktop.palette.resultViewport.scroll.Y() <= 0 {
		t.Fatal("keyboard navigation to the final asset did not scroll the result viewport")
	}
	desktop.palette.Query = "@active"
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	desktop.palette.Query = ">"
	tester.Frame()
	desktop.palette.Query = "@"
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if len(desktop.paletteAssetSearch.assets) != len(assets) {
		t.Fatalf("returning to @ search lost cached rows: state query=%q loaded=%t rows=%d assets=%d total=%d", desktop.paletteAssetSearch.query, desktop.paletteAssetSearch.loaded, len(desktop.paletteAssetSearch.rows), len(desktop.paletteAssetSearch.assets), desktop.paletteAssetSearch.total)
	}
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])

	for range len(assets) - 1 {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	if desktop.palette.resultViewport.scroll.Y() <= 0 {
		t.Fatal("keyboard navigation to the final asset did not scroll before close")
	}
	tester.ClickAt(ui.Point{X: 10, Y: 10})
	tester.Frame()
	if desktop.palette.Open {
		t.Fatal("clicking the backdrop did not close the palette")
	}
	if scroll := desktop.palette.resultViewport.scroll; scroll.X() != 0 || scroll.Y() != 0 {
		t.Fatalf("closed result viewport offset = (%v, %v); want (0, 0)", scroll.X(), scroll.Y())
	}
	desktop.page, desktop.selectedID = canvasPage, 0
	desktop.palette.Open = true
	desktop.palette.Query = "@"
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if scroll := desktop.palette.resultViewport.scroll; scroll.X() != 0 || scroll.Y() != 0 {
		t.Fatalf("reopened result viewport offset = (%v, %v); want (0, 0)", scroll.X(), scroll.Y())
	}
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])
}

func assertActivePaletteAsset(t *testing.T, desktop *Desktop, tester *ui.Tester, assets []PaletteAsset, index int) {
	t.Helper()
	if got := desktop.palette.assetNavigation.activeIndex; got != index {
		t.Fatalf("active asset index %d; want %d", got, index)
	}
	assertSelectedPaletteAsset(t, tester, assets[index])
}

func assertPaletteAssetsInsideViewport(t *testing.T, tester *ui.Tester, assets []PaletteAsset) {
	t.Helper()
	viewport, ok := tester.Find("Palette result viewport")
	if !ok || viewport.W <= 0 || viewport.H <= 0 {
		t.Fatalf("palette result viewport bounds = %#v, found=%t", viewport, ok)
	}
	for _, asset := range assets {
		bounds := paletteAssetBounds(t, tester, asset)
		if bounds.W <= 0 || bounds.H <= 0 || bounds.X < viewport.X || bounds.Y < viewport.Y ||
			bounds.X+bounds.W > viewport.X+viewport.W || bounds.Y+bounds.H > viewport.Y+viewport.H {
			t.Fatalf("palette option %q bounds %#v exceed result viewport %#v", asset.FileName, bounds, viewport)
		}
	}
}

func paletteAssetBounds(t *testing.T, tester *ui.Tester, asset PaletteAsset) ui.Rect {
	t.Helper()
	name := asset.FileName + ", " + asset.FilePath
	option, ok := tester.AccessByRole(ui.RoleListItem, name)
	if !ok {
		t.Fatalf("palette option %q not found: %q", name, tester.Texts())
	}
	return option.Bounds
}

func hoverPaletteAsset(t *testing.T, tester *ui.Tester, asset PaletteAsset) {
	t.Helper()
	bounds := paletteAssetBounds(t, tester, asset)
	tester.MoveTo(ui.Point{X: 0, Y: 0})
	tester.MoveTo(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
	tester.Frame()
}

func clickPaletteAsset(t *testing.T, tester *ui.Tester, asset PaletteAsset) {
	t.Helper()
	bounds := paletteAssetBounds(t, tester, asset)
	tester.ClickAt(ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2})
}
