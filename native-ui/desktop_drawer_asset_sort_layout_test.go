package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeFloatingAssetsControlsStayCompactAndAligned(t *testing.T) {
	_, _, tester, _ := openCanvasPointerFixture(t)
	openCatalogDrawer(t, tester)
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
		drawer := bounds("Assets drawer")
		search, filters, views, list := bounds("Search Assets"), bounds("Filter assets"), bounds("Asset view"), bounds("Asset list")
		if search.W < 96 || filters.W != 28 || search.Y != filters.Y || search.H != filters.H ||
			search.X+search.W >= filters.X || filters.X+filters.W >= views.X ||
			views.X+views.W > drawer.X+drawer.W || list.Y <= search.Y+search.H {
			t.Fatalf("floating Assets controls overlap or misalign at %v: search=%+v filters=%+v views=%+v list=%+v", viewport, search, filters, views, list)
		}
		if _, found := tester.AccessNamed("Asset sort"); found {
			t.Fatal("floating Assets remounted the retired sort control")
		}
	}
	if err := tester.Focus("Filter assets"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if _, shown := tester.AccessByRole(ui.RoleDialog, "Asset filters"); !shown {
		t.Fatal("keyboard activation did not open the aligned filter popover")
	}
}
