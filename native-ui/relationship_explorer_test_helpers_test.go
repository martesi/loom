package nativeui

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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
	switch {
	case len(path) >= 3 && isWindowsDriveLetter(path[0]) && path[1] == ':' && (path[2] == '/' || path[2] == '\\'):
		// A Windows drive letter is a file URI path segment, not an authority.
		path = "/" + strings.ReplaceAll(path, `\`, "/")
	case strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//"):
		// SQLite accepts only an empty or localhost URI authority. Keep a UNC
		// server/share in the path instead of emitting file://server/..., which
		// SQLite rejects. This is URI formatting; it does not assert that a share
		// is mounted or reachable on the current host.
		path = "//" + strings.TrimLeft(strings.ReplaceAll(path, `\`, "/"), "/")
	default:
		path = filepath.ToSlash(path)
	}
	prefix := "file:"
	if strings.HasPrefix(path, "/") {
		prefix += "//"
	}
	return prefix + (&url.URL{Path: path}).EscapedPath() + "?mode=ro"
}

func isWindowsDriveLetter(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

const assetListItemLabelPrefix = "Asset list item "

func parseAssetListItemID(label string) (int64, bool) {
	if !strings.HasPrefix(label, assetListItemLabelPrefix) {
		return 0, false
	}
	rest := strings.TrimPrefix(label, assetListItemLabelPrefix)
	separator := strings.Index(rest, ": ")
	if separator <= 0 || separator+2 >= len(rest) {
		return 0, false
	}
	idText := rest[:separator]
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != idText {
		return 0, false
	}
	return id, true
}

func TestReadOnlySQLiteFileURIEncodesPlatformPaths(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "Windows drive backslashes and reserved path characters",
			path: `C:\Users\Ada Lovelace\repo#100%\.loom\db.sqlite`,
			want: "file:///C:/Users/Ada%20Lovelace/repo%23100%25/.loom/db.sqlite?mode=ro",
		},
		{
			name: "Windows drive slashes and query delimiter",
			path: "C:/repo?draft=1#100%.sqlite",
			want: "file:///C:/repo%3Fdraft=1%23100%25.sqlite?mode=ro",
		},
		{
			name: "UNC path remains an empty-authority path",
			path: `\\server\share\repo #100%\.loom\db.sqlite`,
			want: "file:////server/share/repo%20%23100%25/.loom/db.sqlite?mode=ro",
		},
		{
			name: "Unix reserved path characters",
			path: "/tmp/repo ?#% name/.loom/db.sqlite",
			want: "file:///tmp/repo%20%3F%23%25%20name/.loom/db.sqlite?mode=ro",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := readOnlySQLiteFileURI(test.path); got != test.want {
				t.Fatalf("read-only SQLite URI = %q, want %q", got, test.want)
			}
		})
	}
}

func TestReadOnlyDataVersionUsesExistingDatabaseAndObservesExternalCommit(t *testing.T) {
	dirName := "repo #100%"
	if runtime.GOOS != "windows" {
		dirName += " ? literal\\backslash"
	}
	path := filepath.Join(t.TempDir(), dirName, ".loom", "db.sqlite")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writer, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	writer.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = writer.Close() })
	if _, err := writer.Exec(`CREATE TABLE observer_check (value TEXT NOT NULL)`); err != nil {
		t.Fatalf("create existing observer database: %v", err)
	}
	if _, err := writer.Exec(`INSERT INTO observer_check(value) VALUES ('existing sentinel')`); err != nil {
		t.Fatalf("write existing database sentinel: %v", err)
	}

	observer := openReadOnlyDataVersion(t, path)
	baseline := observer.dataVersion(t)
	var sentinel string
	if err := observer.conn.QueryRowContext(context.Background(), `SELECT value FROM observer_check`).Scan(&sentinel); err != nil || sentinel != "existing sentinel" {
		t.Fatalf("read-only observer could not read existing database sentinel: value=%q err=%v", sentinel, err)
	}
	if _, err := observer.conn.ExecContext(context.Background(), `INSERT INTO observer_check(value) VALUES ('observer write')`); err == nil {
		t.Fatal("read-only observer accepted a write")
	}
	if _, err := writer.Exec(`INSERT INTO observer_check(value) VALUES ('writer commit')`); err != nil {
		t.Fatalf("commit through independent writable connection: %v", err)
	}
	if got := observer.dataVersion(t); got == baseline {
		t.Fatalf("read-only observer did not detect the external commit: data_version stayed %d", got)
	}
	var rows int
	if err := writer.QueryRow(`SELECT count(*) FROM observer_check`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("observer write changed the database: rows=%d err=%v, want the sentinel and writer's committed row", rows, err)
	}
}

func TestReadOnlySQLiteObserverDoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing #?%", ".loom", "db.sqlite")
	db, err := sql.Open("sqlite", readOnlySQLiteFileURI(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int64
	if err := db.QueryRow(`PRAGMA data_version`).Scan(&version); err == nil {
		t.Fatal("read-only observer opened a missing database")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("read-only observer created a missing database: stat err=%v", err)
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
