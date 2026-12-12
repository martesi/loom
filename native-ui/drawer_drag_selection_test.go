package nativeui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeAssetsDragStartSelectsOnlyTheUnselectedSource(t *testing.T) {
	for _, layout := range []string{"List", "Gallery"} {
		t.Run(layout, func(t *testing.T) {
			d, _, tester, fixture := openCanvasShelfDropFixture(t)
			initial := countNativeArrangeHistory(t, fixture.path)
			clickDrawerPaletteControl(t, tester, "Asset sort")
			clickDrawerPaletteControl(t, tester, "Name A to Z")
			if layout == "Gallery" {
				tester.Resize(float32(1440), float32(1250))
				tester.Frame()
				clickDrawerPaletteControl(t, tester, "Asset gallery view")
			}
			at := canvasShelfRowPoint(t, tester, fixture, "a.png")
			tester.ClickAt(ui.Point{X: at.X, Y: at.Y})
			want := []int64{fixture.ids["a.png"]}
			if layout == "List" {
				tester.Advance(time.Second)
				at := canvasShelfRowPoint(t, tester, fixture, "c.png")
				testerClickAtWith(tester, ui.Cmd, ui.Point{X: at.X, Y: at.Y})
				want = append(want, fixture.ids["c.png"])
			}
			tester.Frame()
			if !slices.Equal(d.canvasDrawers.assetsSelection, want) {
				t.Fatalf("initial selection = %v, want %v", d.canvasDrawers.assetsSelection, want)
			}

			b := canvasShelfRowPoint(t, tester, fixture, "b.png")
			tester.Press(ui.Point{X: b.X, Y: b.Y}, 0)
			tester.MoveTo(ui.Point{X: b.X + 1, Y: b.Y})
			tester.Frame()
			if !slices.Equal(d.canvasDrawers.assetsSelection, want) {
				t.Fatal("a press below the drag threshold changed selection")
			}
			tester.MoveTo(ui.Point{X: b.X + 12, Y: b.Y + 8})
			tester.Frame()
			selected := []int64{fixture.ids["b.png"]}
			if !slices.Equal(d.canvasDrawers.assetsSelection, selected) {
				t.Fatalf("typed drag did not select the unselected source: %v", d.canvasDrawers.assetsSelection)
			}
			tester.Key(0, ui.KeyEscape)
			tester.Release(ui.Point{X: b.X + 12, Y: b.Y + 8})
			tester.Frame()
			if !slices.Equal(d.canvasDrawers.assetsSelection, selected) ||
				d.arrangeCommandID != 0 || countNativeArrangeHistory(t, fixture.path) != initial {
				t.Fatal("cancel restored the old selection or committed a drop")
			}
		})
	}
}
