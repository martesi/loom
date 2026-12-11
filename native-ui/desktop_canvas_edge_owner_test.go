package nativeui

import (
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestCanvasFirstModifiedEdgeAfterAssetsStartsFresh(t *testing.T) {
	for _, tc := range []struct {
		name string
		mods ui.Modifiers
		same bool
	}{
		{name: "shift another edge", mods: ui.Shift},
		{name: "shift remembered edge", mods: ui.Shift, same: true},
		{name: "ctrl another edge", mods: ui.Ctrl},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture, _ := seedCanvasMultiEdgeFixture(t)
			camera := service.Viewport{X: 400, Y: 50, Zoom: 1}
			if err := (&service.ImageService{}).SetViewport(fixture.path, camera); err != nil {
				t.Fatal(err)
			}
			recorder := &canvasCurveRecorder{}
			d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
			original := canvasRelationshipFixtureSnapshot(t, fixture.path)
			history := countNativeArrangeHistory(t, fixture.path)
			first, second := original.Relationships[0].ID, original.Relationships[1].ID
			clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, 0)
			openCatalogDrawer(t, tester)
			asset := fixture.ids["a.png"]
			clickDrawerPaletteControl(t, tester, assetListItemLabel(asset, "a.png"))
			if !d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.selectedCanvasEdges, []int64{first}) {
				t.Fatal("fixture did not retain an inactive Canvas edge under Assets ownership")
			}

			target, other := second, first
			if tc.same {
				target, other = first, second
			}
			assertSelection := func(ids ...int64) {
				t.Helper()
				if d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.selectedCanvasEdges, ids) ||
					d.selectedID != 0 || len(d.selectedCanvasIDs) != 0 {
					t.Fatalf("wanted active Canvas edges %v only; edges=%v, Assets owns=%t, cards=%d/%v",
						ids, d.selectedCanvasEdges, d.canvasSelectionUsesAssetsOnUI(), d.selectedID, d.selectedCanvasIDs)
				}
				if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{asset}) {
					t.Fatalf("Canvas click changed remembered Assets selection: %v", d.canvasDrawers.assetsSelection)
				}
			}
			clickCanvasEdgeWithModifiers(t, d, tester, recorder, target, tc.mods)
			assertSelection(target)
			clickCanvasEdgeWithModifiers(t, d, tester, recorder, other, ui.Shift)
			assertSelection(target, other)
			clickCanvasEdgeWithModifiers(t, d, tester, recorder, other, ui.Shift)
			assertSelection(target)
			clickCanvasEdgeWithModifiers(t, d, tester, recorder, other, ui.Ctrl)
			assertSelection(other)
			if d.workspace.Viewport != camera ||
				!reflect.DeepEqual(original, canvasRelationshipFixtureSnapshot(t, fixture.path)) ||
				countNativeArrangeHistory(t, fixture.path) != history {
				t.Fatal("selection changed the camera, graph, geometry, or history")
			}
		})
	}
}
