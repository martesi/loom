package nativeui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"loom/internal/repoconfig"
	_ "modernc.org/sqlite"
)

type repositoryReadSnapshot struct {
	tables      map[string][]string
	images      []repositoryImageSnapshot
	activePaths []string
	config      repoconfig.Config
}

type repositoryImageSnapshot struct {
	id       int64
	filePath string
	width    int
	height   int
	trashed  int
}

func snapshotRepositoryState(t *testing.T, repoPath string) repositoryReadSnapshot {
	t.Helper()
	databasePath := filepath.Join(repoPath, ".loom", "db.sqlite")
	dsn := readOnlySQLiteFileURI(databasePath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close read-only repository snapshot: %v", err)
		}
	}()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("open read-only SQLite snapshot connection for %s: %v", repoPath, err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close read-only SQLite snapshot connection: %v", err)
		}
	}()
	assertSQLiteMainDatabase(t, conn, databasePath, dsn)
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin read-only snapshot for %s: %v", repoPath, err)
	}
	defer tx.Rollback()

	snapshot := repositoryReadSnapshot{tables: make(map[string][]string)}
	tables, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		t.Fatalf("list snapshot tables for %s: %v", repoPath, err)
	}
	var tableNames []string
	for tables.Next() {
		var name string
		if err := tables.Scan(&name); err != nil {
			_ = tables.Close()
			t.Fatalf("scan snapshot table name: %v", err)
		}
		tableNames = append(tableNames, name)
	}
	if err := tables.Err(); err != nil {
		_ = tables.Close()
		t.Fatalf("read snapshot table names: %v", err)
	}
	if err := tables.Close(); err != nil {
		t.Fatalf("close snapshot table names: %v", err)
	}
	for _, name := range tableNames {
		quotedName := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		rows, err := tx.QueryContext(ctx, `SELECT * FROM `+quotedName)
		if err != nil {
			t.Fatalf("read-only snapshot table %q: %v", name, err)
		}
		columns, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			t.Fatalf("read columns for snapshot table %q: %v", name, err)
		}
		var values []string
		for rows.Next() {
			rowValues := make([]any, len(columns))
			destinations := make([]any, len(columns))
			for i := range rowValues {
				destinations[i] = &rowValues[i]
			}
			if err := rows.Scan(destinations...); err != nil {
				_ = rows.Close()
				t.Fatalf("scan snapshot table %q: %v", name, err)
			}
			encoded, err := json.Marshal(rowValues)
			if err != nil {
				_ = rows.Close()
				t.Fatalf("encode snapshot row from %q: %v", name, err)
			}
			values = append(values, string(encoded))
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatalf("read snapshot table %q: %v", name, err)
		}
		if err := rows.Close(); err != nil {
			t.Fatalf("close snapshot table %q: %v", name, err)
		}
		sort.Strings(values)
		snapshot.tables[name] = values
	}

	images, err := tx.QueryContext(ctx, `
		SELECT id, file_path, COALESCE(width, 0), COALESCE(height, 0), trashed
		FROM images ORDER BY id`)
	if err != nil {
		t.Fatalf("read image rows in snapshot: %v", err)
	}
	for images.Next() {
		var image repositoryImageSnapshot
		if err := images.Scan(&image.id, &image.filePath, &image.width, &image.height, &image.trashed); err != nil {
			_ = images.Close()
			t.Fatalf("scan image row in snapshot: %v", err)
		}
		snapshot.images = append(snapshot.images, image)
	}
	if err := images.Err(); err != nil {
		_ = images.Close()
		t.Fatalf("read image rows in snapshot: %v", err)
	}
	if err := images.Close(); err != nil {
		t.Fatalf("close image snapshot rows: %v", err)
	}
	activeRows, err := tx.QueryContext(ctx, `
		SELECT file_path FROM images
		WHERE import_undone = 0 AND trashed = 0 AND archived = 0
		ORDER BY created_at DESC, id DESC`)
	if err != nil {
		t.Fatalf("read active Assets paths in snapshot: %v", err)
	}
	for activeRows.Next() {
		var path string
		if err := activeRows.Scan(&path); err != nil {
			_ = activeRows.Close()
			t.Fatalf("scan active Assets path in snapshot: %v", err)
		}
		snapshot.activePaths = append(snapshot.activePaths, path)
	}
	if err := activeRows.Err(); err != nil {
		_ = activeRows.Close()
		t.Fatalf("read active Assets paths in snapshot: %v", err)
	}
	if err := activeRows.Close(); err != nil {
		t.Fatalf("close active Assets snapshot rows: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("finish read-only repository snapshot: %v", err)
	}

	cfg, err := repoconfig.Load()
	if err != nil {
		t.Fatalf("read recent config snapshot: %v", err)
	}
	snapshot.config = *cfg
	snapshot.config.Recent = append([]repoconfig.RecentRepo(nil), cfg.Recent...)
	// Opening the same repository refreshes OpenedAt; repository membership
	// and ordering are the stable config state compared by these tests.
	return snapshot
}

func assertLoadSideEffects(t *testing.T, repoPath, expiredPath string, snapshot repositoryReadSnapshot) {
	t.Helper()
	if len(snapshot.images) != 3 {
		t.Fatalf("images after LoadCanvas registration/purge = %#v, want three active fixtures", snapshot.images)
	}
	for _, name := range []string{"first.png", "second.png", "third.png"} {
		path := filepath.Join(repoPath, name)
		var found bool
		for _, image := range snapshot.images {
			if image.filePath == path {
				found = true
				if image.width != 32 || image.height != 24 || image.trashed != 0 {
					t.Errorf("registered image %q = %#v, want repaired 32×24 dimensions and active status", name, image)
				}
			}
		}
		if !found {
			t.Errorf("LoadCanvas did not register %q in SQLite", name)
		}
	}
	if len(snapshot.activePaths) != 3 {
		t.Fatalf("independent active Assets query found %d eligible paths: %v", len(snapshot.activePaths), snapshot.activePaths)
	}
	for _, path := range snapshot.activePaths {
		if filepath.Dir(path) != repoPath || filepath.Ext(path) != ".png" {
			t.Errorf("unexpected independently eligible asset path %q", path)
		}
	}
	for _, image := range snapshot.images {
		if image.filePath == expiredPath {
			t.Fatalf("expired trash image remained after LoadCanvas purge: %#v", image)
		}
	}
	if _, err := os.Stat(expiredPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired trash file remains after LoadCanvas purge: %v", err)
	}
	paths := recentRepoPaths(snapshot.config.Recent)
	if len(paths) == 0 || paths[0] != repoPath {
		t.Fatalf("repository open recent paths = %v, want %q first", paths, repoPath)
	}
}

func assertRepositoryDatabaseUnchanged(t *testing.T, before, after repositoryReadSnapshot) {
	t.Helper()
	if !reflect.DeepEqual(before.tables, after.tables) || !reflect.DeepEqual(before.images, after.images) {
		t.Fatalf("read-only SQLite state changed after cancellation/drain: before=%#v after=%#v", before.tables, after.tables)
	}
}

func assertRepositoryStateUnchanged(t *testing.T, repoPath string, before repositoryReadSnapshot) {
	t.Helper()
	after := snapshotRepositoryState(t, repoPath)
	assertRepositoryDatabaseUnchanged(t, before, after)
	if !sameRecentConfig(before.config, after.config) {
		t.Fatalf("global recent-repository config changed after cancellation/drain: before=%#v after=%#v", before.config, after.config)
	}
}

func assertRecentOpenApplied(t *testing.T, before, after repoconfig.Config, openedPath string) {
	t.Helper()
	if before.Language != after.Language {
		t.Fatalf("global config language changed: before=%q after=%q", before.Language, after.Language)
	}
	wantPaths := append([]string{openedPath}, recentRepoPaths(before.Recent)...)
	for i := 1; i < len(wantPaths); i++ {
		if wantPaths[i] == openedPath {
			wantPaths = append(wantPaths[:i], wantPaths[i+1:]...)
		}
	}
	gotPaths := recentRepoPaths(after.Recent)
	if !reflect.DeepEqual(gotPaths, wantPaths) {
		t.Fatalf("recent repository paths after opening %q = %v, want %v", openedPath, gotPaths, wantPaths)
	}
	beforeByPath := make(map[string]repoconfig.RecentRepo, len(before.Recent))
	for _, recent := range before.Recent {
		beforeByPath[recent.Path] = recent
	}
	for _, recent := range after.Recent {
		if recent.Path == openedPath {
			if recent.OpenedAt.IsZero() {
				t.Fatalf("opened repository %q has a zero OpenedAt timestamp", openedPath)
			}
			if previous, ok := beforeByPath[openedPath]; ok && recent.OpenedAt.Before(previous.OpenedAt) {
				t.Fatalf("opening %q moved OpenedAt backwards from %s to %s", openedPath, previous.OpenedAt, recent.OpenedAt)
			}
			continue
		}
		previous, ok := beforeByPath[recent.Path]
		if !ok || !previous.OpenedAt.Equal(recent.OpenedAt) {
			t.Fatalf("unopened recent entry changed: before=%#v after=%#v", previous, recent)
		}
	}
}

func sameRecentConfig(left, right repoconfig.Config) bool {
	if left.Language != right.Language || len(left.Recent) != len(right.Recent) {
		return false
	}
	for i := range left.Recent {
		if left.Recent[i].Path != right.Recent[i].Path || !left.Recent[i].OpenedAt.Equal(right.Recent[i].OpenedAt) {
			return false
		}
	}
	return true
}

func recentRepoPaths(recent []repoconfig.RecentRepo) []string {
	paths := make([]string, len(recent))
	for i, item := range recent {
		paths[i] = item.Path
	}
	return paths
}
