package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRelationshipExplorerKeyboardScrollAndActivateDeepEndpoint(t *testing.T) {
	const windowWidth, windowHeight = 1000, 500
	desktop, dispatcher, tester, ids, rootID, deepID := newDeepRelationshipJourney(t, windowWidth, windowHeight)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	requireDesktopPage(t, desktop, canvasPage)
	fitProjectedCanvas(t, desktop, dispatcher, tester)
	clickCanvasAsset(t, tester, desktop, rootID, "root.png")
	if err := tester.Click("Assets"); err != nil {
		t.Fatalf("open Assets details: %v; texts=%q", err, tester.Texts())
	}
	requireDesktopPage(t, desktop, assetsPage)
	deepLabel := fmt.Sprintf("target-19.png · %d · missing file", deepID)
	deepAction := relationshipActionName(deepLabel)
	requirePageButton(t, tester, desktop, assetsPage, deepAction)
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Asset details")
	window := ui.Rect{W: windowWidth, H: windowHeight}
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || !rectContainedBy(region.Bounds, window) ||
		desktop.assetDetailsScroll.MaxY <= 0 || desktop.assetDetailsScroll.Y != 0 {
		t.Fatalf("Assets detail scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.assetDetailsScroll)
	}
	before, beforeFound := tester.Find(deepLabel)
	if !beforeFound || !rectOutside(before, region.Bounds) {
		t.Fatalf("deep relationship action must start outside the detail viewport: clippedText=%#v found=%v region=%#v window=%#v",
			before, beforeFound, region, window)
	}
	if err := tester.Click(deepAction); err == nil {
		t.Fatalf("deep relationship action was hit-testable before scrolling: text=%#v region=%#v selection=%d",
			before, region, desktop.selectedID)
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
		t.Fatalf("Tab did not focus the first relationship action: focus=%#v accessibility=%#v", focusedAccess(tester), tester.AccessAll())
	}
	initialScrollY := desktop.assetDetailsScroll.Y
	lastScrollY := initialScrollY
	var regionAfter ui.AccessInfo
	var after ui.Rect
	regionAfterFound, found := false, false
	for page := 0; page < 12; page++ {
		if !tester.Focused(firstAction) {
			t.Fatalf("focus left the first relationship action before PageDown %d: focused=%#v scroll=%#v",
				page+1, focusedAccess(tester), desktop.assetDetailsScroll)
		}
		tester.Key(0, ui.KeyPageDown)
		tester.Frame()
		regionAfter, regionAfterFound = tester.AccessByRole(ui.RoleRegion, "Asset details")
		after, found = tester.Find(deepLabel)
		if !regionAfterFound || !found || !rectContainedBy(regionAfter.Bounds, window) {
			t.Fatalf("PageDown %d lost the real scroll owner or deep action: owner=%#v found=%v target=%#v found=%v window=%#v scroll=%#v focus=%#v",
				page+1, regionAfter, regionAfterFound, after, found, window, desktop.assetDetailsScroll, focusedAccess(tester))
		}
		if (after.W <= 0 || after.H <= 0) && !rectOutside(after, regionAfter.Bounds) {
			t.Fatalf("PageDown %d left the clipped Assets target without an outside anchor: target=%#v owner=%#v scroll=%#v focus=%#v",
				page+1, after, regionAfter, desktop.assetDetailsScroll, focusedAccess(tester))
		}
		if desktop.assetDetailsScroll.Y <= lastScrollY || desktop.assetDetailsScroll.Y > desktop.assetDetailsScroll.MaxY {
			t.Fatalf("PageDown %d did not advance the Assets owner: beforeY=%.1f after=%#v owner=%#v target=%#v focus=%#v",
				page+1, lastScrollY, desktop.assetDetailsScroll, regionAfter, after, focusedAccess(tester))
		}
		lastScrollY = desktop.assetDetailsScroll.Y
		if rectContainedBy(after, regionAfter.Bounds) {
			break
		}
	}
	if !regionAfterFound || !found || !rectContainedBy(after, regionAfter.Bounds) || desktop.assetDetailsScroll.Y <= initialScrollY {
		t.Fatalf("bounded PageDown sequence did not reveal the deep relationship action: initialY=%.1f final=%#v owner=%#v target=%#v window=%#v focus=%#v",
			initialScrollY, desktop.assetDetailsScroll, regionAfter, after, window, focusedAccess(tester))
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
		t.Fatalf("Tab did not reach the deep relationship action; bounds=%#v", after)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("keyboard activation selected %d on page %v, want endpoint %d on Assets", desktop.selectedID, desktop.page, deepID)
	}
}
