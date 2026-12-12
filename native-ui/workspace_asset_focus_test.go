package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeCanvasKeyboardFocusSurvivesCulling(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	host, found := window.AccessByRole(ui.RoleRegion, "Canvas viewport")
	if !found {
		t.Fatal("missing Canvas viewport")
	}
	cardA := canvasPointerCard(t, window, fixture, "a.png", false)
	cardB := canvasPointerCard(t, window, fixture, "b.png", false)
	focus := canvasAssetLabel(fixture.ids["b.png"], "b.png")
	focusMountedAssetButton(t, window, focus)
	panPast := func(card ui.Rect) {
		t.Helper()
		d.runOnUI(func() {
			camera := service.Viewport{X: -float64(card.X+card.W-host.Bounds.X) - 5, Zoom: 1}
			d.changeCameraOnUI(camera)
		})
		window.Frame()
	}
	panPast(cardA)
	if _, ok := window.AccessByRole(ui.RoleButton, canvasAssetLabel(fixture.ids["a.png"], "a.png")); ok {
		t.Fatal("camera did not cull the earlier card")
	}
	if item, ok := window.AccessByRole(ui.RoleButton, focus); !ok || !item.Focused {
		t.Fatalf("culling earlier card did not preserve the focused card: %+v found=%t", item, ok)
	}
	window.Key(0, ui.KeyEnter)
	if d.selectedID != fixture.ids["b.png"] {
		t.Fatal("Enter did not select the focused card")
	}

	panPast(cardB)
	if _, ok := window.AccessByRole(ui.RoleButton, focus); ok {
		t.Fatal("camera did not cull the focused card")
	}
	if surface, ok := window.AccessByRole(ui.RoleRegion, "Canvas viewport"); !ok || !surface.Focused {
		t.Fatalf("missing card did not return focus to the Canvas: %+v found=%t", surface, ok)
	}
	window.Key(0, ui.KeySpace)
	if d.selectedID != fixture.ids["b.png"] {
		t.Fatal("Space after culling the focused card activated a different asset")
	}
}

func TestNativeAssetListKeyboardFocusSurvivesReorder(t *testing.T) {
	d, _, window, fixture := openCanvasPointerFixture(t)
	openCatalogDrawer(t, window)
	order := func(order assetSortOrder) {
		d.assetSortAction()(order)
		window.Frame()
	}
	order(assetsNameAscending)
	focus := assetListItemLabel(fixture.ids["a.png"], "a.png")
	focusMountedAssetButton(t, window, focus)
	before, _ := window.AccessByRole(ui.RoleButton, focus)
	order(assetsNameDescending)
	after, ok := window.AccessByRole(ui.RoleButton, focus)
	if !ok || !after.Focused || after.Bounds.Y == before.Bounds.Y {
		t.Fatalf("asset moved without keeping its own keyboard focus: before=%+v after=%+v found=%t", before, after, ok)
	}
	window.Key(0, ui.KeySpace)
	if d.selectedID != 0 || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{fixture.ids["a.png"]}) {
		t.Fatal("Space selected a different asset after reorder")
	}
}

func focusMountedAssetButton(t *testing.T, window *ui.Tester, label string) {
	t.Helper()
	for range 40 {
		if item, ok := window.AccessByRole(ui.RoleButton, label); ok && item.Focused {
			return
		}
		window.Key(0, ui.KeyTab)
	}
	t.Fatalf("Tab did not focus asset %q: %q", label, window.Texts())
}
