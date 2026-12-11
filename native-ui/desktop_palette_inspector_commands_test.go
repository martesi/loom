package nativeui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestNativePaletteInspectorCommandsUseSelectedDrawerAsset(t *testing.T) {
	for _, width := range []int{680, 1200} {
		for _, command := range []struct{ query, field string }{
			{"rename file", "File path"}, {"add tag", "New tag"}, {"save prompt", "Prompt text"},
		} {
			t.Run(fmt.Sprintf("%d/%s", width, command.query), func(t *testing.T) {
				fixture := seedNativeArrangeFixture(t, "Inspector palette", chronolayout.Input{
					Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
					Edges: []chronolayout.Edge{{ID: "ab", Source: "a", Target: "b"}},
				}, nativeArrangeFixtureOptions{})
				api := &service.ImageService{}
				if err := api.SetViewport(fixture.path, service.Viewport{Zoom: 1}); err != nil {
					t.Fatal(err)
				}
				d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, width, 480)
				a, b := fixture.ids["a.png"], fixture.ids["b.png"]
				clickCanvasAsset(t, tester, d, a, "a.png")
				tester.Key(ui.Cmd, ui.KeyB)
				tester.Frame()
				if err := tester.Click(assetListItemLabel(b, "b.png")); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
				if d.selectedID != a || !d.drawerOwnsAssetSelectionOnUI() || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
					t.Fatal("fixture did not separate Canvas and Assets selections")
				}
				openPaletteCommand(t, tester, command.query)
				awaitInspectorReady(t, d, dispatcher, tester)
				if d.inspector == nil || !d.inspector.docked || !d.inspector.scope.drawer || !slices.Equal(d.inspector.scope.ids, []int64{b}) ||
					d.selectedID != a || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{b}) {
					t.Fatalf("command did not keep selected asset %d in the Inspector drawer; Canvas=%d; inspector=%+v", b, d.selectedID, d.inspector)
				}
				panel, hasPanel := tester.AccessByRole(ui.RoleRegion, "Inspector details")
				field, hasField := tester.AccessByRole(ui.RoleTextField, command.field)
				if !hasPanel || !hasField || !field.Focused || field.Offscreen || !rectContainedBy(field.Bounds, panel.Bounds) {
					t.Fatalf("command did not focus the visible %s field: panel=%+v field=%+v found=%t", command.field, panel, field, hasField)
				}
				if !d.canvasDrawers.inspectorVisible || d.canvasDrawers.assetsVisible != (width > canvasDrawerCompactViewport) {
					t.Fatalf("wrong drawer state for width %d", width)
				}
			})
		}
	}
}

func TestNativePaletteInspectorFileNeedsOneAssetWhileTagUsesSelection(t *testing.T) {
	fixture := seedNativeArrangeFixture(t, "Inspector palette selection", chronolayout.Input{
		Nodes: []chronolayout.Node{{ID: "a", Width: 100, Height: 90}, {ID: "b", Width: 100, Height: 90}},
	}, nativeArrangeFixtureOptions{})
	d, dispatcher, tester := openNativeArrangeJourney(t, fixture.path, 680, 480)
	tester.Key(ui.Cmd, ui.KeyB)
	tester.Frame()
	if err := tester.Click(assetListItemLabel(fixture.ids["a.png"], "a.png")); err != nil {
		t.Fatal(err)
	}
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Frame()
	if len(d.canvasDrawers.assetsSelection) != 2 {
		t.Fatal("fixture did not select both Assets rows")
	}
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Type("rename file")
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !d.palette.Open || d.canvasDrawers.inspectorOpen || d.inspector != nil {
		t.Fatal("one-file Palette action accepted multiple assets")
	}
	tester.Key(0, ui.KeyEscape)
	openPaletteCommand(t, tester, "add tag")
	awaitInspectorReady(t, d, dispatcher, tester)
	if d.inspector == nil || !d.inspector.docked || !d.inspector.scope.drawer || len(d.inspector.scope.ids) != 2 || !tester.Focused("New tag") {
		t.Fatal("tag command did not keep both selected assets in the Inspector")
	}
}
