package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeCanvasAssetSortStaysCompactAndAligned(t *testing.T) {
	d, dispatcher, tester, _ := openCanvasPointerFixture(t)
	openCatalogDrawer(t, tester)
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetViews.busy }, nil, "saved asset views")
	tester.Frame()

	bounds := func(label string) ui.Rect {
		t.Helper()
		node, ok := tester.AccessNamed(label)
		if !ok {
			t.Fatalf("no visible control named %q", label)
		}
		return node.Bounds
	}
	for _, viewport := range [][2]int{{680, 480}, {1200, 800}} {
		tester.Resize(float32(viewport[0]), float32(viewport[1]))
		tester.Frame()
		trigger := bounds("Asset sort")
		savedView := bounds("Saved asset view")
		listView := bounds("Asset list view")
		search := bounds("Search Assets")
		filters := bounds("Filters")
		list := bounds("Asset list")
		right := trigger.X + trigger.W
		if trigger.W < 106 || trigger.W > 110 || right != savedView.X+savedView.W ||
			trigger.X <= listView.X+listView.W || trigger.Y != listView.Y {
			t.Fatalf("sort is not compact and aligned at %v: sort=%+v saved view=%+v list view=%+v", viewport, trigger, savedView, listView)
		}
		if search.X != list.X || filters.X+filters.W-right != 8 ||
			search.Y-trigger.Y-trigger.H < 14 || list.Y < search.Y+search.H+16 {
			t.Fatalf("search and list spacing at %v: sort=%+v search=%+v filters=%+v list=%+v", viewport, trigger, search, filters, list)
		}
	}
	tester.Resize(float32(680), float32(480))
	tester.Frame()
	if err := tester.Click("Asset sort"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if d.assetSort != assetsOldestFirst || !tester.HasText("Oldest first") || !tester.Focused("Asset sort") {
		t.Fatalf("keyboard sort did not update the active option or retain focus: %v", d.assetSort)
	}
}
