package nativeui

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeNarrowInspectorSelectsAndClearsTheActiveAssets(t *testing.T) {
	for _, action := range []string{"Palette select all", "Keyboard select all", "Palette clear", "Pinned Escape", "Temporary Escape"} {
		t.Run(action, func(t *testing.T) {
			d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			tester.Resize(float32(680), float32(480))
			tester.Frame()
			a, b, c := fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]
			clickCanvasAsset(t, tester, d, a, "a.png")
			openCatalogDrawer(t, tester)
			clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
			tester.Key(ui.Cmd, ui.KeyI)
			awaitInspectorReady(t, d, dispatcher, tester)
			for _, at := range tester.Untracked() {
				if strings.Contains(at, "desktop_drawer_inspector.go:") {
					t.Errorf("Inspector read a one-time signal outside a binding at %s", at)
				}
			}
			if d.drawerAssetsVisibleOnUI() || d.selectedID != a ||
				d.inspector == nil || !slices.Equal(d.inspector.scope.ids, []int64{b}) {
				t.Fatal("fixture must show Assets B in the Inspector with Assets closed and Canvas A remembered")
			}
			if action != "Temporary Escape" {
				clickDrawerPaletteControl(t, tester, "Pin Inspector drawer")
			}

			switch action {
			case "Palette select all", "Keyboard select all":
				if action == "Palette select all" {
					openPaletteCommand(t, tester, "Select all in active surface")
				} else {
					tester.Key(ui.Cmd, ui.KeyA)
					tester.Frame()
				}
				awaitInspectorReady(t, d, dispatcher, tester)
				want := []int64{a, b, c}
				slices.Sort(want)
				if d.inspector == nil || !d.inspector.scope.drawer || !slices.Equal(sortedSelection(d.inspector.scope.ids), want) ||
					!d.canvasDrawers.inspectorVisible || d.drawerAssetsVisibleOnUI() ||
					d.selectedID != a || len(d.selectedCanvasIDs) != 0 || !tester.HasText("3 assets selected") {
					t.Fatalf("select all did not select the Assets in the open Inspector: %v; %q", d.canvasDrawers.assetsSelection, tester.Texts())
				}
				return
			case "Palette clear":
				openPaletteCommand(t, tester, "Clear selection")
			case "Pinned Escape":
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
			case "Temporary Escape":
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
				if d.canvasDrawers.inspectorVisible || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
					t.Fatal("first Escape must close the temporary Inspector without clearing Assets")
				}
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
			}
			if len(d.canvasDrawers.assetsSelection) != 0 || d.hasCanvasSelectionOnUI() ||
				d.canvasDrawers.inspectorVisible != (action != "Temporary Escape") {
				t.Fatalf("%s did not clear active selection without revealing the other surface: %q", action, tester.Texts())
			}
			if action != "Temporary Escape" && !tester.HasText("No Selection") {
				t.Fatal("pinned Inspector did not show its empty state")
			}
			openCatalogDrawer(t, tester)
			row, ok := tester.AccessNamed(assetListItemLabel(b, "b.png"))
			if !ok || row.Checked {
				t.Fatalf("reopening Assets restored the cleared row: %+v", row)
			}
		})
	}
}

func sortedSelection(ids []int64) []int64 {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return ids
}
