package nativeui

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func newSQLiteLogicalSnapshotFixture(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), `repo with spaces`, ".loom", "db.sqlite")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE prompts (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, prompt_hash TEXT NOT NULL, text TEXT NOT NULL, negative TEXT, created_at TEXT NOT NULL)`,
		`CREATE TABLE images (id INTEGER PRIMARY KEY AUTOINCREMENT, file_path TEXT NOT NULL, prompt_id INTEGER, file_size INTEGER, content_hash TEXT, canvas_x REAL, canvas_y REAL, canvas_w REAL, canvas_h REAL)`,
		`CREATE TABLE relationships (id INTEGER PRIMARY KEY AUTOINCREMENT, source_image_id INTEGER, derived_image_id INTEGER)`,
		`CREATE TABLE tags (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`,
		`CREATE TABLE image_tags (image_id INTEGER NOT NULL, tag_id INTEGER NOT NULL)`,
		`CREATE TABLE duplicate_rows (value TEXT)`,
		`CREATE TABLE without_rowid_rows (key TEXT PRIMARY KEY, value BLOB) WITHOUT ROWID`,
		`CREATE TABLE typed_values (id INTEGER PRIMARY KEY, value)`,
		`CREATE INDEX idx_prompts_hash ON prompts(prompt_hash)`,
		`CREATE TRIGGER prompt_hash_noop AFTER UPDATE OF prompt_hash ON prompts BEGIN SELECT 1; END`,
		`INSERT INTO prompts(name, prompt_hash, text, negative, created_at) VALUES ('Named', 'hash-before', 'prompt', 'negative', '2020-01-02T00:00:00Z')`,
		`INSERT INTO images(file_path, prompt_id, file_size, content_hash, canvas_x, canvas_y, canvas_w, canvas_h) VALUES ('fixture.png', 1, 128, 'image-hash', 10.5, 20.25, 30.5, 40.25)`,
		`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (1, 2)`,
		`INSERT INTO tags(name) VALUES ('one'), ('two')`,
		`INSERT INTO image_tags(image_id, tag_id) VALUES (1, 1)`,
		`INSERT INTO duplicate_rows(value) VALUES ('same'), ('same')`,
		`INSERT INTO without_rowid_rows(key, value) VALUES ('fixture', X'0100')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("seed logical snapshot fixture with %q: %v", statement, err)
		}
	}
	for id, value := range []any{nil, "", []byte{}, "a\x00b", []byte{0}} {
		if _, err := db.Exec(`INSERT INTO typed_values(id, value) VALUES (?, ?)`, id+1, value); err != nil {
			_ = db.Close()
			t.Fatalf("seed SQLite storage class %d: %v", id, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dbPath
}

func execSQLiteLogicalSnapshotFixture(t *testing.T, dbPath string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("mutate logical snapshot fixture with %q: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
