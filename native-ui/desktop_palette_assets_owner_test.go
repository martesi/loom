package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativePaletteFindUsesActiveCanvasSelection(t *testing.T) {
	for _, scope := range []struct {
		name   string
		closed bool
	}{
		{"visible Assets", false},
		{"closed Assets", true},
	} {
		t.Run(scope.name, func(t *testing.T) {
			for _, dispatch := range []string{"keyboard", "stale action"} {
				t.Run(dispatch, func(t *testing.T) {
					d, _, tester, fixture := openCanvasPointerFixture(t)
					tester.SetSize(1200, 800)
					tester.Frame()
					a, b := fixture.ids["a.png"], fixture.ids["b.png"]
					clickCanvasAsset(t, tester, d, a, "a.png")
					expectDrawerPaletteAvailability(t, tester, "Find in Assets", true)
					expectDrawerPaletteAvailability(t, tester, "Locate in Assets", true)
					openCatalogDrawer(t, tester)
					clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
					if scope.closed {
						tester.Key(ui.Cmd, ui.KeyB)
						tester.Frame()
					}
					if !d.canvasSelectionUsesAssetsOnUI() || d.selectedID != a ||
						!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) ||
						d.drawerAssetsVisibleOnUI() == scope.closed {
						t.Fatal("fixture did not give Assets ownership of a different item")
					}

					recent := slices.Clone(d.paletteRecentIDs)
					if dispatch == "keyboard" {
						tester.Key(ui.Cmd, ui.KeyK)
						tester.Frame()
						tester.Type("find in assets")
						if !tester.HasText("No matching commands") {
							t.Error("Find or Locate in Assets is available for a remembered Canvas selection")
						}
						tester.Key(0, ui.KeyEnter)
						tester.Frame()
						if !d.palette.Open {
							t.Error("Enter closed the empty command palette")
						}
					} else {
						// Invoke cached command IDs after another surface has taken ownership.
						d.runOnUI(func() {
							d.runPaletteActionOnUI("find-in-assets", nil)
							d.runPaletteActionOnUI("locate-selection", nil)
						})
						tester.Frame()
					}
					if !d.canvasSelectionUsesAssetsOnUI() || d.selectedID != a ||
						!slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) ||
						d.drawerAssetsVisibleOnUI() == scope.closed || !slices.Equal(d.paletteRecentIDs, recent) {
						t.Fatal("reveal changed Assets selection, drawer state, or Recent")
					}
				})
			}
		})
	}
}

func TestNativePaletteFindRevealsExplicitCanvasSelection(t *testing.T) {
	fixture, _ := seedCanvasMultiEdgeFixture(t)
	recorder := &canvasCurveRecorder{}
	d, _, tester := openNativeArrangeJourney(t, fixture.path, 1200, 800, recorder)
	a := fixture.ids["a.png"]
	clickCanvasAsset(t, tester, d, a, "a.png")
	openPaletteCommand(t, tester, "locate in assets")
	assertPaletteRevealedDrawerAsset(t, d, tester, a, "a.png")

	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	edge := canvasRelationshipFixtureSnapshot(t, fixture.path).Relationships[1]
	selectPaintedRelationship(t, d, tester, recorder, edge.ID)
	openPaletteCommand(t, tester, "go to derived")
	if d.palette.Open || d.selectedID != edge.DerivedImageID || d.canvasSelectionUsesAssetsOnUI() ||
		d.drawerAssetsVisibleOnUI() {
		t.Fatal("Go to derived did not select the exact endpoint in Canvas")
	}
	openPaletteCommand(t, tester, "find in assets")
	assertPaletteRevealedDrawerAsset(t, d, tester, edge.DerivedImageID, "c.png")
}
