package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFindInAssetsRevealsOffscreenSelection(t *testing.T) {
	prior := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = prior })
	fixtures := make([]paletteWorkspaceAsset, 42)
	for i := range fixtures {
		fixtures[i].name = fmt.Sprintf("asset-%02d.png", i)
	}
	const target = "asset-27.png"
	fixtures[27].pairedWith = "asset-28.png"
	for _, gallery := range []bool{false, true} {
		t.Run(fmt.Sprintf("gallery=%t", gallery), func(t *testing.T) {
			workspace, ids := loadPaletteWorkspace(t, "find in assets", fixtures)
			d, _, tester := openPreviewWindowMedia(t, workspace.Repository.Path)
			tester.Resize(680, 480)
			tester.Frame()
			d.runOnUI(func() {
				d.assetSortActionOnUI()(assetsNameAscending)
				d.setAssetGalleryOnUI(gallery)
			})
			tester.Frame()
			id := ids[target]
			find := func() {
				t.Helper()
				item := canvasPointerCard(t, tester, nativeArrangeFixture{ids: ids}, target, false)
				tester.RightClickAt(ui.Point{X: item.X + item.W/2, Y: item.Y + item.H/2})
				clickCanvasMenuItem(t, tester, "Find in Assets")
				tester.Frame()
				tester.Frame()
			}
			find()
			assertPaletteRevealedDrawerAsset(t, d, tester, id, target)
			listLabel := "Asset list"
			if gallery {
				listLabel = "Asset gallery"
			}
			view, ok := tester.AccessNamed(listLabel)
			if !ok {
				t.Fatal("missing Assets view")
			}
			tester.Scroll(ui.Point{X: view.Bounds.X + 30, Y: view.Bounds.Y + 45}, 0, -5000)
			tester.Frame()
			if row, found := tester.AccessNamed(assetListItemLabel(id, target)); found && !row.Offscreen {
				t.Fatalf("fixture didn't scroll selected item away: %+v", row)
			}
			find()
			assertPaletteRevealedDrawerAsset(t, d, tester, id, target)
		})
	}
}
