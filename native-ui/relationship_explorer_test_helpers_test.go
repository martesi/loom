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

func rectIntersection(a, b ui.Rect) ui.Rect {
	x1 := max(a.X, b.X)
	y1 := max(a.Y, b.Y)
	x2 := min(a.X+a.W, b.X+b.W)
	y2 := min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return ui.Rect{}
	}
	return ui.Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}
