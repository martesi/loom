package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasRelationshipExplorerPointerScrollAndActivateDeepEndpoint(t *testing.T) {
	desktop, _, tester, _, rootID, deepID := newDeepRelationshipJourney(t, 1000, 500)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(fmt.Sprintf("root.png · %d", rootID)); err != nil {
		t.Fatalf("select root through mounted Canvas: %v; texts=%q", err, tester.Texts())
	}
	deepAction := relationshipActionName(fmt.Sprintf("target-19.png · %d", deepID))
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || desktop.canvasRelScroll.MaxY <= 0 || desktop.canvasRelScroll.Y != 0 {
		t.Fatalf("Canvas relationship scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.canvasRelScroll)
	}
	visibleRegion := rectIntersection(region.Bounds, ui.Rect{W: 1000, H: 500})
	if visibleRegion.W <= 0 || visibleRegion.H <= 0 {
		t.Fatalf("Canvas relationship region has no visible intersection with the tester window: region=%#v", region)
	}
	before, found := tester.AccessByRole(ui.RoleButton, deepAction)
	if found && rectContainedBy(before.Bounds, visibleRegion) {
		t.Fatalf("deep Canvas relationship action unexpectedly starts in view: action=%#v region=%#v", before, region)
	}
	tester.Scroll(visibleRegion.X+visibleRegion.W/2, visibleRegion.Y+visibleRegion.H/2, 0, 1200)
	tester.Frame()
	regionAfter, regionAfterFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	visibleRegionAfter := rectIntersection(regionAfter.Bounds, ui.Rect{W: 1000, H: 500})
	after, found := tester.AccessByRole(ui.RoleButton, deepAction)
	if !regionAfterFound || !found || !rectContainedBy(after.Bounds, visibleRegionAfter) ||
		desktop.canvasRelScroll.Y <= 0 || desktop.canvasRelScroll.Y > desktop.canvasRelScroll.MaxY {
		t.Fatalf("pointer scrolling did not bring the deep Canvas action into its viewport: before=%#v after=%#v region=%#v found=%v scroll=%#v",
			before, after, regionAfter, found, desktop.canvasRelScroll)
	}
	if err := tester.Click(deepAction); err != nil || desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("pointer activation: err=%v selected %d on page %v, want endpoint %d on Assets", err, desktop.selectedID, desktop.page, deepID)
	}
}

func TestCanvasRelationshipExplorerKeyboardScrollAndActivateDeepEndpoint(t *testing.T) {
	desktop, _, tester, ids, rootID, deepID := newDeepRelationshipJourney(t, 1000, 500)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(fmt.Sprintf("root.png · %d", rootID)); err != nil {
		t.Fatalf("select root through mounted Canvas: %v; texts=%q", err, tester.Texts())
	}
	deepAction := relationshipActionName(fmt.Sprintf("target-19.png · %d", deepID))
	firstAction := relationshipActionName(fmt.Sprintf("target-00.png · %d", ids["target-00.png"]))
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || desktop.canvasRelScroll.MaxY <= 0 || desktop.canvasRelScroll.Y != 0 {
		t.Fatalf("Canvas relationship scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.canvasRelScroll)
	}
	visibleRegion := rectIntersection(region.Bounds, ui.Rect{W: 1000, H: 500})
	if visibleRegion.W <= 0 || visibleRegion.H <= 0 {
		t.Fatalf("Canvas relationship region has no visible intersection with the tester window: region=%#v", region)
	}
	before, beforeFound := tester.AccessByRole(ui.RoleButton, deepAction)
	if beforeFound && rectContainedBy(before.Bounds, visibleRegion) {
		t.Fatalf("deep Canvas relationship action unexpectedly starts in view: action=%#v region=%#v", before, region)
	}
	focusedFirst := false
	for i := 0; i < 100; i++ {
		tester.Key(0, ui.KeyTab)
		if tester.Focused(firstAction) {
			focusedFirst = true
			break
		}
	}
	if !focusedFirst {
		t.Fatalf("Tab did not focus the first Canvas relationship action: %q", tester.Texts())
	}
	beforeScrollY := desktop.canvasRelScroll.Y
	tester.Key(0, ui.KeyPageDown)
	tester.Frame()
	regionAfter, regionAfterFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	visibleRegionAfter := rectIntersection(regionAfter.Bounds, ui.Rect{W: 1000, H: 500})
	after, found := tester.AccessByRole(ui.RoleButton, deepAction)
	if !regionAfterFound || !found || !rectContainedBy(after.Bounds, visibleRegionAfter) ||
		desktop.canvasRelScroll.Y <= beforeScrollY || desktop.canvasRelScroll.Y > desktop.canvasRelScroll.MaxY {
		t.Fatalf("PageDown did not bring the deep Canvas action into its viewport: before=%#v after=%#v region=%#v found=%v scroll=%#v",
			before, after, regionAfter, found, desktop.canvasRelScroll)
	}
	focusedDeep := false
	for i := 0; i < 100; i++ {
		tester.Key(0, ui.KeyTab)
		if tester.Focused(deepAction) {
			focusedDeep = true
			break
		}
	}
	if !focusedDeep {
		t.Fatalf("Tab did not focus the deep Canvas relationship action: bounds=%#v", after.Bounds)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("keyboard activation selected %d on page %v, want endpoint %d on Assets", desktop.selectedID, desktop.page, deepID)
	}
}
