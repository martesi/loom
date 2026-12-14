package nativeui

import (
	"context"
	"database/sql"
	"fmt"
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
	// Match the app's bounded wait if a preview session is recovering the WAL.
	dsn := readOnlySQLiteFileURI(path) + "&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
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
	assertSQLiteMainDatabase(t, conn, path, dsn)
	observer.dataVersion(t)
	return observer
}

func sqliteFileURI(path, mode string) string {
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
	return prefix + (&url.URL{Path: path}).EscapedPath() + "?mode=" + mode
}

func readOnlySQLiteFileURI(path string) string {
	return sqliteFileURI(path, "ro")
}

func assertSQLiteMainDatabase(t *testing.T, conn *sql.Conn, intendedPath, dsn string) {
	t.Helper()
	rows, err := conn.QueryContext(context.Background(), "PRAGMA database_list")
	if err != nil {
		t.Fatalf("PRAGMA database_list failed: intended=%q dsn=%q: %v", intendedPath, dsn, err)
	}
	defer rows.Close()
	var mainPath string
	for rows.Next() {
		var sequence int
		var name, file string
		if err := rows.Scan(&sequence, &name, &file); err != nil {
			t.Fatalf("scan PRAGMA database_list: intended=%q dsn=%q: %v", intendedPath, dsn, err)
		}
		if name == "main" {
			mainPath = file
			break
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read PRAGMA database_list: intended=%q dsn=%q returned-main=%q: %v", intendedPath, dsn, mainPath, err)
	}
	if mainPath == "" {
		t.Fatalf("SQLite main database has no filesystem path: intended=%q dsn=%q returned-main=%q", intendedPath, dsn, mainPath)
	}
	wantInfo, wantErr := os.Stat(intendedPath)
	gotInfo, gotErr := os.Stat(mainPath)
	if wantErr != nil || gotErr != nil || !os.SameFile(wantInfo, gotInfo) {
		t.Fatalf("SQLite connection opened a different file: intended=%q (stat err=%v), dsn=%q, PRAGMA database_list main=%q (stat err=%v), same-file=%v",
			intendedPath, wantErr, dsn, mainPath, gotErr, wantErr == nil && gotErr == nil && os.SameFile(wantInfo, gotInfo))
	}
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
	writerDSN := sqliteFileURI(path, "rwc")
	writerDB, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		t.Fatal(err)
	}
	writerDB.SetMaxOpenConns(1)
	writer, err := writerDB.Conn(context.Background())
	if err != nil {
		_ = writerDB.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = writer.Close()
		_ = writerDB.Close()
	})
	if _, err := writer.ExecContext(context.Background(), `CREATE TABLE observer_check (value TEXT NOT NULL)`); err != nil {
		t.Fatalf("create existing observer database: %v", err)
	}
	if _, err := writer.ExecContext(context.Background(), `INSERT INTO observer_check(value) VALUES ('existing sentinel')`); err != nil {
		t.Fatalf("write existing database sentinel: %v", err)
	}
	assertSQLiteMainDatabase(t, writer, path, writerDSN)

	observer := openReadOnlyDataVersion(t, path)
	baseline := observer.dataVersion(t)
	var sentinel string
	if err := observer.conn.QueryRowContext(context.Background(), `SELECT value FROM observer_check`).Scan(&sentinel); err != nil || sentinel != "existing sentinel" {
		t.Fatalf("read-only observer could not read existing database sentinel: value=%q err=%v", sentinel, err)
	}
	if _, err := observer.conn.ExecContext(context.Background(), `INSERT INTO observer_check(value) VALUES ('observer write')`); err == nil {
		t.Fatal("read-only observer accepted a write")
	}
	if _, err := writer.ExecContext(context.Background(), `INSERT INTO observer_check(value) VALUES ('writer commit')`); err != nil {
		t.Fatalf("commit through independent writable connection: %v", err)
	}
	assertSQLiteMainDatabase(t, writer, path, writerDSN)
	if got := observer.dataVersion(t); got == baseline {
		t.Fatalf("read-only observer did not detect the external commit: data_version stayed %d", got)
	}
	var rows int
	if err := writer.QueryRowContext(context.Background(), `SELECT count(*) FROM observer_check`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("observer write changed the database: rows=%d err=%v, want the sentinel and writer's committed row", rows, err)
	}
}

func TestReadOnlySQLiteObserverDoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	dsn := readOnlySQLiteFileURI(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int64
	if err := db.QueryRow(`PRAGMA data_version`).Scan(&version); err == nil {
		t.Fatalf("read-only observer opened missing file: intended=%q dsn=%q", path, dsn)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("read-only observer created a missing database: intended=%q dsn=%q stat err=%v", path, dsn, err)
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

func workspacePageButtonName(desktop *Desktop, want workspacePage, name string) (string, error) {
	if desktop == nil {
		return "", fmt.Errorf("workspace is not mounted; expected page %v for button %q", want, name)
	}
	if desktop.page != want {
		return "", fmt.Errorf("workspace page = %v, want %v for button %q", desktop.page, want, name)
	}
	return name, nil
}

func requireDesktopPage(t *testing.T, desktop *Desktop, want workspacePage) {
	t.Helper()
	if _, err := workspacePageButtonName(desktop, want, ""); err != nil {
		t.Fatal(err)
	}
}

func requirePageButton(t *testing.T, tester *ui.Tester, desktop *Desktop, page workspacePage, name string) ui.AccessInfo {
	t.Helper()
	name, err := workspacePageButtonName(desktop, page, name)
	if err != nil {
		t.Fatal(err)
	}
	button, found := tester.AccessByRole(ui.RoleButton, name)
	if !found {
		t.Fatalf("expected exact button %q on workspace page %v; accessibility=%#v", name, page, tester.AccessAll())
	}
	return button
}

func clickAssetListItem(t *testing.T, tester *ui.Tester, desktop *Desktop, id int64, fileName string) {
	t.Helper()
	name := assetListItemLabel(id, fileName)
	requirePageButton(t, tester, desktop, assetsPage, name)
	if err := tester.Click(name); err != nil {
		t.Fatalf("click Assets-list item %q: %v", name, err)
	}
}

func clickVisibleAssetListItem(t *testing.T, tester *ui.Tester, desktop *Desktop, id int64, fileName string, window ui.Rect) {
	t.Helper()
	name := assetListItemLabel(id, fileName)
	button := requirePageButton(t, tester, desktop, assetsPage, name)
	region, found := tester.AccessByRole(ui.RoleRegion, "Asset list")
	if !found || !rectContainedBy(region.Bounds, window) || !rectContainedBy(button.Bounds, region.Bounds) {
		t.Fatalf("Assets row is not visible inside its mounted list: row=%q button=%#v list=%#v found=%v window=%#v",
			name, button, region, found, window)
	}
	if err := tester.Click(name); err != nil {
		t.Fatalf("hit-tested visible Assets row %q: %v", name, err)
	}
}

func canvasAssetLabel(id int64, fileName string) string {
	return fmt.Sprintf("%s · %d", fileName, id)
}

func clickCanvasAsset(t *testing.T, tester *ui.Tester, desktop *Desktop, id int64, fileName string) {
	t.Helper()
	// Canvas projection samples the host width after the first layout pass binds
	// its handle. Advance a frame before looking for projected View cards.
	tester.Frame()
	name := canvasAssetLabel(id, fileName)
	requirePageButton(t, tester, desktop, canvasPage, name)
	if err := tester.Click(name); err != nil {
		t.Fatalf("click Canvas asset %q: %v", name, err)
	}
}

func fitProjectedCanvas(t *testing.T, desktop *Desktop, dispatcher *queuedDispatcher, tester *ui.Tester) {
	t.Helper()
	for range 2 {
		tester.Frame()
	}
	button, found := tester.AccessNamed("Fit View")
	if !found || button.Disabled {
		t.Fatalf("Fit is unavailable for the projected canvas: %#v found=%t", button, found)
	}
	if err := tester.Click("Fit View"); err != nil {
		t.Fatalf("fit projected canvas before selecting an offscreen node: %v", err)
	}
	tester.Frame()
	id := desktop.cameraCommandID
	if id == 0 {
		t.Fatal("Fit did not enqueue a camera command")
	}
	awaitCommand(t, desktop.owner, id)
	finishNativeCameraUI(t, desktop, dispatcher, tester, id)
}

func clickRelationshipAction(t *testing.T, tester *ui.Tester, desktop *Desktop, page workspacePage, endpoint string) {
	t.Helper()
	name := relationshipActionName(endpoint)
	requirePageButton(t, tester, desktop, page, name)
	if err := tester.Click(name); err != nil {
		t.Fatalf("click relationship action %q: %v", name, err)
	}
}

func clickRelationshipActionInScrollRegion(t *testing.T, tester *ui.Tester, desktop *Desktop, actionName, regionName string, ownerScroll, otherScroll *ui.ScrollState, window ui.Rect) {
	t.Helper()
	page := assetsPage
	if regionName == "Canvas relationships" {
		page = canvasPage
	} else if regionName != "Asset details" {
		t.Fatalf("unsupported relationship scroll region %q", regionName)
	}
	if !strings.HasPrefix(actionName, "Go to related asset: ") {
		t.Fatalf("relationship selector does not use the relationship-action contract: %q", actionName)
	}
	button := requirePageButton(t, tester, desktop, page, actionName)
	region, regionFound := tester.AccessByRole(ui.RoleRegion, regionName)
	if !regionFound || !rectContainedBy(region.Bounds, window) {
		t.Fatalf("relationship action %q was found as %#v, but its scroll owner is missing or outside the window: owner=%#v found=%v window=%#v",
			actionName, button, region, regionFound, window)
	}
	if (button.Bounds.W <= 0 || button.Bounds.H <= 0) && !rectOutside(button.Bounds, region.Bounds) {
		t.Fatalf("clipped relationship action anchor starts inside its owner: action=%q button=%#v owner=%#v",
			actionName, button, region)
	}
	lastY := ownerScroll.Y()
	otherY := otherScroll.Y()
	var buttonFound bool
	for event := 0; event < 12 && !rectContainedBy(button.Bounds, region.Bounds); event++ {
		pointX := region.Bounds.X + region.Bounds.W/2
		pointY := region.Bounds.Y + region.Bounds.H/2
		deltaY := float32(180)
		if button.Bounds.Y < region.Bounds.Y {
			deltaY = -deltaY
		}
		tester.Scroll(ui.Point{X: pointX, Y: pointY}, 0, deltaY)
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
		movedTowardTarget := (deltaY > 0 && ownerScroll.Y() > lastY) || (deltaY < 0 && ownerScroll.Y() < lastY)
		if !movedTowardTarget || ownerScroll.Y() < 0 || ownerScroll.Y() > ownerScroll.MaxY() || otherScroll.Y() != otherY {
			t.Fatalf("relationship scroll event %d did not move only the intended owner toward action %q: beforeY=%.1f owner=%#v otherY=%.1f target=%#v",
				event+1, actionName, lastY, *ownerScroll, otherScroll.Y(), button.Bounds)
		}
		lastY = ownerScroll.Y()
	}
	if !rectContainedBy(button.Bounds, region.Bounds) {
		t.Fatalf("bounded scrolling did not reveal relationship action %q: owner=%#v button=%#v scroll=%#v",
			actionName, region, button.Bounds, *ownerScroll)
	}
	if err := tester.Click(actionName); err != nil {
		t.Fatalf("hit-tested relationship action %q: %v", actionName, err)
	}
}

func clickVisibleWorkspaceTarget(t *testing.T, tester *ui.Tester, desktop *Desktop, page workspacePage, targetName string, window ui.Rect) {
	t.Helper()
	if page == canvasPage {
		tester.Frame()
	}
	button := requirePageButton(t, tester, desktop, page, targetName)
	if !rectContainedBy(button.Bounds, window) {
		t.Fatalf("workspace button is not visible in the physical window: target=%q button=%#v found=%v window=%#v",
			targetName, button, true, window)
	}
	if err := tester.Click(targetName); err != nil {
		t.Fatalf("hit-tested workspace target %q: %v", targetName, err)
	}
}

func TestWorkspacePageButtonNameRejectsWrongPageBeforeInput(t *testing.T) {
	desktop := &Desktop{page: canvasPage}
	if name, err := workspacePageButtonName(desktop, assetsPage, assetListItemLabel(7, "portrait.png")); err == nil || name != "" {
		t.Fatalf("Assets selector was accepted on the Canvas page: name=%q err=%v", name, err)
	}
	if name, err := workspacePageButtonName(desktop, canvasPage, canvasAssetLabel(7, "portrait.png")); err != nil || name != "portrait.png · 7" {
		t.Fatalf("Canvas selector rejected on the Canvas page: name=%q err=%v", name, err)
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
