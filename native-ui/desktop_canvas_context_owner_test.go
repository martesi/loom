package nativeui

import (
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeEdgeContextMenuTakesSelectionFromAssets(t *testing.T) {
	for _, drawer := range []string{"visible", "focus", "closed"} {
		for _, target := range []string{"other edge", "same edge", "remembered group member"} {
			t.Run(drawer+"/"+target, func(t *testing.T) {
				fixture, _ := seedCanvasMultiEdgeFixture(t)
				camera := service.Viewport{X: 400, Y: 50, Zoom: 1}
				if err := (&service.ImageService{}).SetViewport(fixture.path, camera); err != nil {
					t.Fatal(err)
				}
				recorder := &canvasCurveRecorder{}
				d, _, tester := openNativeArrangeJourney(t, fixture.path, 1440, 960, recorder)
				d.runOnUI(func() { d.fileClipboard = &fixtureFileClipboard{} })
				before := canvasRelationshipFixtureSnapshot(t, fixture.path)
				history := countNativeArrangeHistory(t, fixture.path)
				first, second := before.Relationships[0].ID, before.Relationships[1].ID
				clickCanvasEdgeWithModifiers(t, d, tester, recorder, first, 0)
				edge, remembered := second, []int64{first}
				switch target {
				case "same edge":
					edge = first
				case "remembered group member":
					clickCanvasEdgeWithModifiers(t, d, tester, recorder, second, ui.Shift)
					edge, remembered = first, []int64{first, second}
				}
				openCatalogDrawer(t, tester)
				asset := fixture.ids["b.png"]
				clickDrawerPaletteControl(t, tester, assetListItemLabel(asset, "b.png"))
				switch drawer {
				case "focus":
					tester.Key(ui.Cmd, ui.KeyBackslash)
				case "closed":
					closeCatalogDrawer(t, tester)
				}
				tester.Frame()
				if !d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.selectedCanvasEdges, remembered) ||
					d.drawerAssetsVisibleOnUI() != (drawer == "visible") || d.focusCanvas != (drawer == "focus") {
					t.Fatal("fixture did not retain the Canvas selection under Assets ownership")
				}
				oldClipboard := d.currentClipboardScopeOnUI(false)
				if oldClipboard.path == "" || !oldClipboard.drawer {
					t.Fatal("fixture did not admit clipboard on the retained Assets surface")
				}
				revision := d.paletteContextRevision
				rightClickPaintedContextEdge(t, d, tester, recorder, edge)
				if d.canvasSelectionUsesAssetsOnUI() || !slices.Equal(d.selectedCanvasEdges, []int64{edge}) ||
					!slices.Equal(d.canvasDrawers.assetsSelection, []int64{asset}) ||
					d.drawerAssetsVisibleOnUI() != (drawer == "visible") || d.focusCanvas != (drawer == "focus") {
					t.Fatalf("edge context menu did not acquire only the targeted edge: Canvas=%v Assets=%v owner=%t",
						d.selectedCanvasEdges, d.canvasDrawers.assetsSelection, d.canvasSelectionUsesAssetsOnUI())
				}
				if d.paletteContextRevision == revision || d.clipboardScopeCurrentOnUI(oldClipboard) {
					t.Fatal("edge ownership change did not invalidate prior Assets context")
				}
				for _, label := range []string{"Reverse relationship", "Remove selected relationships"} {
					if item, found := tester.AccessByRole(ui.RoleMenuItem, label); !found || item.Disabled {
						t.Fatalf("explicit edge context action %q is disabled or missing", label)
					}
				}
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
				if d.canvasContextMenu != nil || d.trashConfirmation != nil || d.arrangeCommandID != 0 ||
					d.workspace.Viewport != camera || !reflect.DeepEqual(canvasRelationshipFixtureSnapshot(t, fixture.path), before) ||
					countNativeArrangeHistory(t, fixture.path) != history {
					t.Fatal("opening and canceling the context menu changed the repository or camera")
				}
			})
		}
	}
}
