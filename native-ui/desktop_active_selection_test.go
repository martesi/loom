package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeNarrowDrawerSelectsAndClearsTheActiveAssets(t *testing.T) {
	for _, action := range []string{"Select all results", "Keyboard select all", "Clear selection", "Escape"} {
		t.Run(action, func(t *testing.T) {
			d, _, tester, fixture := openCanvasPointerFixture(t)
			tester.Resize(float32(680), float32(480))
			tester.Frame()
			a, b, c := fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]
			clickCanvasAsset(t, tester, d, a, "a.png")
			openCatalogDrawer(t, tester)
			label := assetListItemLabel(b, "b.png")
			clickDrawerPaletteControl(t, tester, label)
			if d.selectedID != a || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
				t.Fatal("Canvas and Assets must retain independent selections")
			}
			switch action {
			case "Select all results", "Keyboard select all":
				if action == "Select all results" {
					clickDrawerPaletteControl(t, tester, "Select all results")
				} else {
					tester.Key(ui.Cmd, ui.KeyA)
					tester.Frame()
				}
				want := sortedSelection([]int64{a, b, c})
				if !slices.Equal(sortedSelection(d.canvasDrawers.assetsSelection), want) ||
					d.selectedID != a || len(d.selectedCanvasIDs) != 0 {
					t.Fatalf("select all did not target the narrow Assets drawer: %v", d.canvasDrawers.assetsSelection)
				}
			case "Clear selection", "Escape":
				if action == "Clear selection" {
					runWorkspaceCommand(t, d, tester, "clear-selection")
				} else {
					tester.Key(0, ui.KeyEscape)
					tester.Frame()
					if d.drawerAssetsVisibleOnUI() || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
						t.Fatal("first Escape must close Assets without clearing its selection")
					}
					tester.Key(0, ui.KeyEscape)
					tester.Frame()
				}
				if len(d.canvasDrawers.assetsSelection) != 0 {
					t.Fatalf("%s did not clear the Assets selection: %q", action, tester.Texts())
				}
				openCatalogDrawer(t, tester)
				row, ok := tester.AccessNamed(label)
				if !ok || row.Checked {
					t.Fatalf("reopening Assets restored the cleared row: %+v", row)
				}
			}
		})
	}
}

func sortedSelection(ids []int64) []int64 {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return ids
}
