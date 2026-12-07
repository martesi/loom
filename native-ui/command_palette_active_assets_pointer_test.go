package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDesktopActivePaletteResultViewportResets(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Scrollable palette", []paletteWorkspaceAsset{
		{name: "first.png"}, {name: "second.png"}, {name: "third.png"},
		{name: "fourth.png"}, {name: "fifth.png"}, {name: "sixth.png"},
		{name: "seventh.png"}, {name: "eighth.png"},
	})
	assets := paletteAssetsForWorkspace(workspace)
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])

	for range len(assets) - 1 {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	if desktop.palette.resultViewport.scroll.Y <= 0 {
		t.Fatal("keyboard navigation to the final asset did not scroll the result viewport")
	}
	desktop.palette.Query = "@active"
	tester.Frame()
	desktop.palette.Query = ">"
	tester.Frame()
	desktop.palette.Query = "@"
	tester.Frame()
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])

	for range len(assets) - 1 {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	if desktop.palette.resultViewport.scroll.Y <= 0 {
		t.Fatal("keyboard navigation to the final asset did not scroll before close")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.palette.Open {
		t.Fatal("Enter on the final asset did not close the palette")
	}
	desktop.page, desktop.selectedID = canvasPage, 0
	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester.Frame()
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])
	assertActivePaletteAsset(t, desktop, tester, assets, 0)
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
	tester.Move(0, 0)
	tester.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
	tester.Frame()
}

func clickPaletteAsset(t *testing.T, tester *ui.Tester, asset PaletteAsset) {
	t.Helper()
	bounds := paletteAssetBounds(t, tester, asset)
	tester.ClickAt(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
}
