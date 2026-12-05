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
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String() + "?mode=ro"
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

func focusedAccess(tester *ui.Tester) []ui.AccessInfo {
	var focused []ui.AccessInfo
	for _, access := range tester.AccessAll() {
		if access.Focused {
			focused = append(focused, access)
		}
	}
	return focused
}
