package nativeui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/native-ui/chronolayout"
)

func TestFloatingAssetsMenuCentersPlacedImageWithoutTakingSelection(t *testing.T) {
	isolateConfigDir(t)
	previous := extendedWorkspace
	extendedWorkspace = false
	t.Cleanup(func() { extendedWorkspace = previous })
	for _, scenario := range []struct {
		width   int
		missing bool
	}{{680, false}, {1200, false}, {680, true}} {
		t.Run(fmt.Sprintf("%d/missing=%t", scenario.width, scenario.missing), func(t *testing.T) {
			fixture := seedNativeArrangeFixture(t, "Asset center", chronolayout.Input{
				Nodes: []chronolayout.Node{{ID: "a", Width: 112, Height: 100}, {ID: "b", Width: 112, Height: 100}},
				Edges: []chronolayout.Edge{{Source: "a", Target: "b", PairingOrder: 1}},
			}, nativeArrangeFixtureOptions{})
			if scenario.missing {
				if err := os.Remove(filepath.Join(fixture.path, "a.png")); err != nil {
					t.Fatal(err)
				}
			}
			d, _, tester := openNativeArrangeJourney(t, fixture.path, scenario.width, 480)
			if row := rowForName(d.workspace.Assets, "a.png"); row.ID != fixture.ids["a.png"] || row.Missing != scenario.missing {
				t.Fatalf("unexpected fixture asset availability: %+v", row)
			}
			tester.Key(ui.Cmd, ui.KeyB)
			tester.Frame()
			label := assetListItemLabel(fixture.ids["a.png"], "a.png")
			before := d.workspace.Viewport
			selected := d.selectedID
			if err := tester.RightClick(label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if scenario.missing && tester.HasText("Preview") {
				t.Fatal("missing original should still suppress Preview")
			}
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
