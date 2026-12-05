package nativeui

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

type readOnlyDataVersion struct {
	conn *sql.Conn
}

func openReadOnlyDataVersion(t *testing.T, path string) readOnlyDataVersion {
	t.Helper()
	// PRAGMA data_version on this dedicated observer connection detects commits
	// made by other connections after its baseline. It does not detect filesystem
	// changes or writes made before the observer was opened.
	uri := readOnlySQLiteFileURI(path)
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		_ = db.Close()
	})
	observer := readOnlyDataVersion{conn: conn}
	observer.dataVersion(t)
	return observer
}

func readOnlySQLiteFileURI(path string) string {
	path = filepath.ToSlash(path)
	if len(path) >= 3 && path[1] == ':' && path[2] == '/' {
		// A Windows drive letter is a file URI path segment, not an authority.
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String() + "?mode=ro"
}

func TestReadOnlySQLiteFileURIKeepsWindowsDriveInPath(t *testing.T) {
	got := readOnlySQLiteFileURI("C:/Users/test repo/.loom/db.sqlite")
	want := "file:///C:/Users/test%20repo/.loom/db.sqlite?mode=ro"
	if got != want {
		t.Fatalf("Windows read-only SQLite URI = %q, want %q", got, want)
	}
}

func (observer readOnlyDataVersion) dataVersion(t *testing.T) int64 {
	t.Helper()
	var version int64
	if err := observer.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func rectContainedBy(inner, outer ui.Rect) bool {
	return inner.W > 0 && inner.H > 0 && outer.W > 0 && outer.H > 0 &&
		inner.X >= outer.X && inner.Y >= outer.Y &&
		inner.X+inner.W <= outer.X+outer.W && inner.Y+inner.H <= outer.Y+outer.H
}

func rectIntersects(a, b ui.Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func rectOutside(rect, owner ui.Rect) bool {
	if rect.W <= 0 || rect.H <= 0 {
		return rect.X < owner.X || rect.X >= owner.X+owner.W ||
			rect.Y < owner.Y || rect.Y >= owner.Y+owner.H
	}
	return !rectIntersects(rect, owner)
}

func clickRelationshipActionInScrollRegion(t *testing.T, tester *ui.Tester, actionName, regionName string, ownerScroll, otherScroll *ui.ScrollState, window ui.Rect) {
	t.Helper()
	button, buttonFound := tester.AccessByRole(ui.RoleButton, actionName)
	region, regionFound := tester.AccessByRole(ui.RoleRegion, regionName)
	if !buttonFound || !regionFound || !rectContainedBy(region.Bounds, window) {
		t.Fatalf("relationship action or scroll owner is missing: action=%q button=%#v found=%v owner=%#v found=%v window=%#v",
			actionName, button, buttonFound, region, regionFound, window)
	}
	if (button.Bounds.W <= 0 || button.Bounds.H <= 0) && !rectOutside(button.Bounds, region.Bounds) {
		t.Fatalf("clipped relationship action anchor starts inside its owner: action=%q button=%#v owner=%#v",
			actionName, button, region)
	}
	lastY := ownerScroll.Y
	otherY := otherScroll.Y
	for event := 0; event < 12 && !rectContainedBy(button.Bounds, region.Bounds); event++ {
		pointX := region.Bounds.X + region.Bounds.W/2
		pointY := region.Bounds.Y + region.Bounds.H/2
		deltaY := float32(180)
		if button.Bounds.Y < region.Bounds.Y {
			deltaY = -deltaY
		}
		tester.Scroll(pointX, pointY, 0, deltaY)
		tester.Frame()
		button, buttonFound = tester.AccessByRole(ui.RoleButton, actionName)
		region, regionFound = tester.AccessByRole(ui.RoleRegion, regionName)
		if !buttonFound || !regionFound || !rectContainedBy(region.Bounds, window) {
			t.Fatalf("relationship scroll event %d lost the action or owner: action=%q button=%#v found=%v owner=%#v found=%v scroll=%#v",
				event+1, actionName, button, buttonFound, region, regionFound, *ownerScroll)
		}
		if (button.Bounds.W <= 0 || button.Bounds.H <= 0) && !rectOutside(button.Bounds, region.Bounds) {
			t.Fatalf("relationship scroll event %d left a clipped action anchor inside its owner: action=%q button=%#v owner=%#v scroll=%#v",
				event+1, actionName, button, region, *ownerScroll)
		}
		movedTowardTarget := (deltaY > 0 && ownerScroll.Y > lastY) || (deltaY < 0 && ownerScroll.Y < lastY)
		if !movedTowardTarget || ownerScroll.Y < 0 || ownerScroll.Y > ownerScroll.MaxY || otherScroll.Y != otherY {
			t.Fatalf("relationship scroll event %d did not move only the intended owner toward action %q: beforeY=%.1f owner=%#v otherY=%.1f target=%#v",
				event+1, actionName, lastY, *ownerScroll, otherScroll.Y, button.Bounds)
		}
		lastY = ownerScroll.Y
	}
	if !rectContainedBy(button.Bounds, region.Bounds) {
		t.Fatalf("bounded scrolling did not reveal relationship action %q: owner=%#v button=%#v scroll=%#v",
			actionName, region, button.Bounds, *ownerScroll)
	}
	if err := tester.Click(actionName); err != nil {
		t.Fatalf("hit-tested relationship action %q: %v", actionName, err)
	}
}

func clickVisibleWorkspaceTarget(t *testing.T, tester *ui.Tester, targetName string, window ui.Rect) {
	t.Helper()
	button, found := tester.AccessByRole(ui.RoleButton, targetName)
	if !found || !rectContainedBy(button.Bounds, window) {
		t.Fatalf("workspace button is not visible in the physical window: target=%q button=%#v found=%v window=%#v",
			targetName, button, found, window)
	}
	if err := tester.Click(targetName); err != nil {
		t.Fatalf("hit-tested workspace target %q: %v", targetName, err)
	}
}

func focusedAccess(tester *ui.Tester) []ui.AccessInfo {
	var focused []ui.AccessInfo
	for _, access := range tester.AccessAll() {
		if access.Focused {
			focused = append(focused, access)
		}
	}
	return focused
}
