package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRelationshipExplorerKeyboardScrollAndActivateDeepEndpoint(t *testing.T) {
	desktop, _, tester, ids, rootID, deepID := newDeepRelationshipJourney(t, 1400, 900)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click(fmt.Sprintf("root.png · %d", rootID)); err != nil {
		t.Fatalf("select placed root on Canvas: %v; texts=%q", err, tester.Texts())
	}
	if err := tester.Click("Assets"); err != nil {
		t.Fatalf("open Assets details: %v; texts=%q", err, tester.Texts())
	}
	deepLabel := fmt.Sprintf("target-19.png · %d", deepID)
	deepAction := relationshipActionName(deepLabel)
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Asset details")
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || desktop.assetDetailsScroll.MaxY <= 0 || desktop.assetDetailsScroll.Y != 0 {
		t.Fatalf("Assets detail scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.assetDetailsScroll)
	}
	before, beforeFound := tester.AccessByRole(ui.RoleButton, deepAction)
	if beforeFound && rectContainedBy(before.Bounds, region.Bounds) {
		t.Fatalf("deep relationship action unexpectedly starts inside the detail viewport: action=%#v region=%#v", before, region)
	}
	// Focus a child relationship action first. PageDown must then scroll its
	// actual parent surface through the focus chain, not through pointer hover.
	firstAction := relationshipActionName(fmt.Sprintf("target-00.png · %d", ids["target-00.png"]))
	focusedFirst := false
	for i := 0; i < 100; i++ {
		tester.Key(0, ui.KeyTab)
		if tester.Focused(firstAction) {
			focusedFirst = true
			break
		}
	}
	if !focusedFirst {
		t.Fatalf("Tab did not focus the first relationship action: %q", tester.Texts())
	}
	beforeScrollY := desktop.assetDetailsScroll.Y
	tester.Key(0, ui.KeyPageDown)
	tester.Frame()
	regionAfter, regionAfterFound := tester.AccessByRole(ui.RoleRegion, "Asset details")
	after, found := tester.AccessByRole(ui.RoleButton, deepAction)
	if !regionAfterFound || !found || !rectContainedBy(after.Bounds, regionAfter.Bounds) ||
		desktop.assetDetailsScroll.Y <= beforeScrollY || desktop.assetDetailsScroll.Y > desktop.assetDetailsScroll.MaxY {
		t.Fatalf("keyboard scrolling did not bring the deep relationship action into the detail viewport: before=%#v after=%#v region=%#v found=%v scroll=%#v",
			before, after, regionAfter, found, desktop.assetDetailsScroll)
	}
	focused := false
	for i := 0; i < 100; i++ {
		tester.Key(0, ui.KeyTab)
		if tester.Focused(deepAction) {
			focused = true
			break
		}
	}
	if !focused {
		t.Fatalf("Tab did not reach the deep relationship action; bounds=%#v", after.Bounds)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("keyboard activation selected %d on page %v, want endpoint %d on Assets", desktop.selectedID, desktop.page, deepID)
	}
}
