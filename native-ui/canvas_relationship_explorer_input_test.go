package nativeui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCanvasRelationshipExplorerPointerScrollAndActivateDeepEndpoint(t *testing.T) {
	const windowWidth, windowHeight = 1000, 500
	desktop, dispatcher, tester, _, rootID, deepID := newDeepRelationshipJourney(t, 1000, 500)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	requireDesktopPage(t, desktop, canvasPage)
	fitProjectedCanvas(t, desktop, dispatcher, tester)
	clickCanvasAsset(t, tester, desktop, rootID, "root.png")
	deepLabel := fmt.Sprintf("target-19.png · %d · missing file", deepID)
	deepAction := relationshipActionName(deepLabel)
	requirePageButton(t, tester, desktop, canvasPage, deepAction)
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	window := ui.Rect{W: windowWidth, H: windowHeight}
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || !rectContainedBy(region.Bounds, window) ||
		desktop.canvasRelScroll.MaxY <= 0 || desktop.canvasRelScroll.Y != 0 {
		t.Fatalf("Canvas relationship scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.canvasRelScroll)
	}
	pointX, pointY := region.Bounds.X+region.Bounds.W/2, region.Bounds.Y+region.Bounds.H/2
	before, found := tester.Find(deepLabel)
	if !found || !rectOutside(before, region.Bounds) {
		t.Fatalf("deep Canvas relationship action must start outside its viewport: clippedText=%#v found=%v region=%#v window=%#v",
			before, found, region, window)
	}
	if err := tester.Click(deepAction); err == nil {
		t.Fatalf("deep Canvas action was hit-testable before scrolling: text=%#v region=%#v selection=%d",
			before, region, desktop.selectedID)
	}
	otherOwnerY := desktop.assetDetailsScroll.Y
	lastY := desktop.canvasRelScroll.Y
	var regionAfter ui.AccessInfo
	var after ui.Rect
	regionAfterFound, afterFound := false, false
	for event := 0; event < 12; event++ {
		tester.Scroll(pointX, pointY, 0, 180)
		tester.Frame()
		regionAfter, regionAfterFound = tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
		after, afterFound = tester.Find(deepLabel)
		if !regionAfterFound || !afterFound || !rectContainedBy(regionAfter.Bounds, window) {
			t.Fatalf("pointer event %d lost the Canvas scroll owner or deep action: point=(%.1f,%.1f) owner=%#v found=%v target=%#v found=%v window=%#v scroll=%#v",
				event+1, pointX, pointY, regionAfter, regionAfterFound, after, afterFound, window, desktop.canvasRelScroll)
		}
		if (after.W <= 0 || after.H <= 0) && !rectOutside(after, regionAfter.Bounds) {
			t.Fatalf("pointer event %d left the clipped Canvas target without an outside anchor: target=%#v owner=%#v scroll=%#v",
				event+1, after, regionAfter, desktop.canvasRelScroll)
		}
		if desktop.canvasRelScroll.Y <= lastY || desktop.canvasRelScroll.Y > desktop.canvasRelScroll.MaxY || desktop.assetDetailsScroll.Y != otherOwnerY {
			t.Fatalf("pointer event %d did not advance only the Canvas owner: point=(%.1f,%.1f) beforeY=%.1f canvas=%#v assetsY=%.1f target=%#v",
				event+1, pointX, pointY, lastY, desktop.canvasRelScroll, desktop.assetDetailsScroll.Y, after)
		}
		lastY = desktop.canvasRelScroll.Y
		if rectContainedBy(after, regionAfter.Bounds) {
			break
		}
	}
	if !regionAfterFound || !afterFound || !rectContainedBy(after, regionAfter.Bounds) || desktop.canvasRelScroll.Y <= 0 {
		t.Fatalf("bounded precise pointer scroll did not reveal the deep Canvas action: point=(%.1f,%.1f) initial=%#v final=%#v owner=%#v target=%#v window=%#v",
			pointX, pointY, before, desktop.canvasRelScroll, regionAfter, after, window)
	}
	if err := tester.Click(deepAction); err != nil || desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("pointer activation: err=%v selected %d on page %v, want endpoint %d on Assets", err, desktop.selectedID, desktop.page, deepID)
	}
}

func TestCanvasRelationshipExplorerKeyboardScrollAndActivateDeepEndpoint(t *testing.T) {
	const windowWidth, windowHeight = 1000, 500
	desktop, dispatcher, tester, ids, rootID, deepID := newDeepRelationshipJourney(t, 1000, 500)
	if err := tester.Click("Canvas"); err != nil {
		t.Fatal(err)
	}
	requireDesktopPage(t, desktop, canvasPage)
	fitProjectedCanvas(t, desktop, dispatcher, tester)
	clickCanvasAsset(t, tester, desktop, rootID, "root.png")
	deepLabel := fmt.Sprintf("target-19.png · %d · missing file", deepID)
	deepAction := relationshipActionName(deepLabel)
	requirePageButton(t, tester, desktop, canvasPage, deepAction)
	firstAction := relationshipActionName(fmt.Sprintf("target-00.png · %d", ids["target-00.png"]))
	region, regionFound := tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
	window := ui.Rect{W: windowWidth, H: windowHeight}
	if !regionFound || region.Bounds.W <= 0 || region.Bounds.H <= 0 || !rectContainedBy(region.Bounds, window) ||
		desktop.canvasRelScroll.MaxY <= 0 || desktop.canvasRelScroll.Y != 0 {
		t.Fatalf("Canvas relationship scroll surface is not mounted at its initial position: region=%#v found=%v scroll=%#v",
			region, regionFound, desktop.canvasRelScroll)
	}
	before, beforeFound := tester.Find(deepLabel)
	if !beforeFound || !rectOutside(before, region.Bounds) {
		t.Fatalf("deep Canvas relationship action must start outside its viewport: clippedText=%#v found=%v region=%#v window=%#v",
			before, beforeFound, region, window)
	}
	if err := tester.Click(deepAction); err == nil {
		t.Fatalf("deep Canvas action was hit-testable before scrolling: text=%#v region=%#v selection=%d",
			before, region, desktop.selectedID)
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
		t.Fatalf("Tab did not focus the first Canvas relationship action: focus=%#v accessibility=%#v",
			focusedAccess(tester), tester.AccessAll())
	}
	initialY := desktop.canvasRelScroll.Y
	lastY := initialY
	var regionAfter ui.AccessInfo
	var after ui.Rect
	regionAfterFound, found := false, false
	for page := 0; page < 12; page++ {
		if !tester.Focused(firstAction) {
			t.Fatalf("focus left the first Canvas relationship action before PageDown %d: focused=%#v scroll=%#v",
				page+1, focusedAccess(tester), desktop.canvasRelScroll)
		}
		tester.Key(0, ui.KeyPageDown)
		tester.Frame()
		regionAfter, regionAfterFound = tester.AccessByRole(ui.RoleRegion, "Canvas relationships")
		after, found = tester.Find(deepLabel)
		if !regionAfterFound || !found || !rectContainedBy(regionAfter.Bounds, window) {
			t.Fatalf("PageDown %d lost the Canvas owner or deep action: owner=%#v found=%v target=%#v found=%v window=%#v scroll=%#v focus=%#v",
				page+1, regionAfter, regionAfterFound, after, found, window, desktop.canvasRelScroll, focusedAccess(tester))
		}
		if (after.W <= 0 || after.H <= 0) && !rectOutside(after, regionAfter.Bounds) {
			t.Fatalf("PageDown %d left the clipped Canvas target without an outside anchor: target=%#v owner=%#v scroll=%#v focus=%#v",
				page+1, after, regionAfter, desktop.canvasRelScroll, focusedAccess(tester))
		}
		if desktop.canvasRelScroll.Y <= lastY || desktop.canvasRelScroll.Y > desktop.canvasRelScroll.MaxY {
			t.Fatalf("PageDown %d did not advance the Canvas owner: beforeY=%.1f after=%#v owner=%#v target=%#v focus=%#v",
				page+1, lastY, desktop.canvasRelScroll, regionAfter, after, focusedAccess(tester))
		}
		lastY = desktop.canvasRelScroll.Y
		if rectContainedBy(after, regionAfter.Bounds) {
			break
		}
	}
	if !regionAfterFound || !found || !rectContainedBy(after, regionAfter.Bounds) || desktop.canvasRelScroll.Y <= initialY {
		t.Fatalf("bounded PageDown sequence did not reveal the deep Canvas action: initialY=%.1f final=%#v owner=%#v target=%#v window=%#v focus=%#v",
			initialY, desktop.canvasRelScroll, regionAfter, after, window, focusedAccess(tester))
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
		t.Fatalf("Tab did not focus the deep Canvas relationship action: bounds=%#v", after)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != deepID || desktop.page != assetsPage {
		t.Fatalf("keyboard activation selected %d on page %v, want endpoint %d on Assets", desktop.selectedID, desktop.page, deepID)
	}
}
