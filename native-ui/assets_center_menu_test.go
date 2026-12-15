package nativeui

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/native-ui/chronolayout"
)

func TestFloatingAssetsMenuCentersPlacedImageWithoutTakingSelection(t *testing.T) {
	isolateConfigDir(t)
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, width := range []int{680, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Asset center", chronolayout.Input{
				Nodes: []chronolayout.Node{{ID: "a", Width: 112, Height: 100}, {ID: "b", Width: 112, Height: 100}},
				Edges: []chronolayout.Edge{{Source: "a", Target: "b", PairingOrder: 1}},
			}, nativeArrangeFixtureOptions{})
			d, _, tester := openNativeArrangeJourney(t, fixture.path, width, 480)
			tester.Key(ui.Cmd, ui.KeyB)
			tester.Frame()
			label := assetListItemLabel(fixture.ids["a.png"], "a.png")
			before := d.workspace.Viewport
			selected := d.selectedID
			if err := tester.RightClick(label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if err := tester.Click("Center on Canvas"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			after := d.workspace.Viewport
			box := canvasPointerCard(t, tester, fixture, "a.png", false)
			host := committedCanvasBounds(t, tester)
			if after == before || after.Zoom != before.Zoom || math.Abs(float64(box.X+box.W/2-host.X-host.W/2)) > 2 ||
				math.Abs(float64(box.Y+box.H/2-host.Y-host.H/2)) > 2 {
				t.Fatalf("Center changed camera %v to %v, image=%v host=%v", before, after, box, host)
			}
			if d.selectedID != selected || !d.canvasDrawers.assetsVisible || !tester.Focused(label) {
				t.Fatalf("Center lost Assets focus or changed selection: selection=%d focus=%v", d.selectedID, tester.Focused(label))
			}
		})
	}
}
