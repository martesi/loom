package nativeui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeModifiedCanvasSelectionStartsFreshFromAssets(t *testing.T) {
	for _, gesture := range []string{"Shift-click", "Shift-marquee"} {
		t.Run(gesture, func(t *testing.T) {
			d, dispatcher, tester, fixture := openCanvasPointerFixture(t)
			tester.SetSize(680, 480)
			tester.Frame()
			a, b, c := fixture.ids["a.png"], fixture.ids["b.png"], fixture.ids["c.png"]
			clickCanvasAsset(t, tester, d, a, "a.png")
			openCatalogDrawer(t, tester)
			clickDrawerPaletteControl(t, tester, assetListItemLabel(b, "b.png"))
			tester.Key(ui.Cmd, ui.KeyI)
			awaitInspectorReady(t, d, dispatcher, tester)
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if !d.canvasSelectionUsesAssetsOnUI() || d.drawerAssetsVisibleOnUI() || d.selectedID != a {
				t.Fatal("fixture did not retain hidden Assets and remembered Canvas")
			}
			if gesture == "Shift-click" {
				at := canvasPointerCard(t, tester, fixture, "c.png", false)
				tester.ClickAtWith(ui.Shift, at.X+at.W/2, at.Y+at.H/2)
				tester.Frame()
			} else {
				var action func(ui.InputEvent, []displayedCanvasBox) bool
				adapter := ui.NewTester(func(ctx *ui.Context) {
					d.runOnUI(func() { action = d.canvasPointerActionOnUI(ctx) })
					ui.Box(ctx).Fill()
				}, 300, 300)
				adapter.Frame()
				boxes := []displayedCanvasBox{
					{item: service.ImageInfo{ID: a}, bounds: ui.Rect{X: 40, Y: 40, W: 40, H: 40}},
					{item: service.ImageInfo{ID: c}, bounds: ui.Rect{X: 180, Y: 100, W: 40, H: 40}},
				}
				if !action(ui.InputEvent{Kind: ui.InputPointerDown, X: 170, Y: 110, Mods: ui.Shift}, boxes) ||
					!action(ui.InputEvent{Kind: ui.InputPointerMove, X: 208, Y: 135, Mods: ui.Shift}, boxes) ||
					!action(ui.InputEvent{Kind: ui.InputPointerUp, X: 208, Y: 135, Mods: ui.Shift}, boxes) {
					t.Fatal("marquee pointer journey did not complete")
				}
			}
			if d.canvasSelectionUsesAssetsOnUI() || d.selectedID != c || len(d.selectedCanvasIDs) != 0 {
				t.Fatalf("want Canvas C only; selected=%v + %v (A=%d B=%d C=%d)", d.selectedID, d.selectedCanvasIDs, a, b, c)
			}

			if gesture == "Shift-marquee" {
				return
			}

			// Once Canvas owns selection, Shift adds to and removes from the
			// active group, and Ctrl/Meta preserves a selected card.
			tester.Advance(time.Second)
			old := canvasPointerCard(t, tester, fixture, "a.png", false)
			x, y := old.X+old.W/2, old.Y+old.H/2
			tester.ClickAtWith(ui.Shift, x, y)
			tester.Frame()
			if d.selectedID != c || !slices.Equal(d.selectedCanvasIDs, []int64{a}) {
				t.Fatalf("Canvas Shift-click did not extend its active selection: %d + %v", d.selectedID, d.selectedCanvasIDs)
			}
			tester.Advance(time.Second)
			tester.ClickAtWith(ui.Cmd, x, y)
			tester.Frame()
			if d.selectedID != c || !slices.Equal(d.selectedCanvasIDs, []int64{a}) {
				t.Fatalf("Canvas Ctrl/Meta click changed its active selected group: %d + %v", d.selectedID, d.selectedCanvasIDs)
			}
			tester.Advance(time.Second)
			tester.ClickAtWith(ui.Shift, x, y)
			tester.Frame()
			if d.selectedID != c || len(d.selectedCanvasIDs) != 0 {
				t.Fatalf("Canvas Shift-click did not toggle a selected card off: %d + %v", d.selectedID, d.selectedCanvasIDs)
			}
		})
	}
}
