package nativeui

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSQLiteLogicalSnapshotIncludesSchemaAndSequence(t *testing.T) {
	dbPath := newSQLiteLogicalSnapshotFixture(t)
	state, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"prompts", "images", "relationships", "tags", "image_tags", "sqlite_sequence"} {
		if _, found := state.Tables[table]; !found {
			t.Errorf("snapshot omitted table %q", table)
		}
	}
	for _, want := range []struct{ kind, name string }{
		{"index", "idx_prompts_hash"},
		{"trigger", "prompt_hash_noop"},
	} {
		found := false
		for _, object := range state.Schema {
			if object.Type == want.kind && object.Name == want.name && object.SQL != nil {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("snapshot omitted %s %q", want.kind, want.name)
		}
	}
}

func TestSQLiteLogicalSnapshotDetectsPersistentRowAndSchemaChanges(t *testing.T) {
	tests := []struct {
		name   string
		change string
	}{
		{name: "prompt hash", change: `UPDATE prompts SET prompt_hash = 'hash-after' WHERE id = 1`},
		{name: "prompt timestamp", change: `UPDATE prompts SET created_at = '2024-02-03T04:05:06Z' WHERE id = 1`},
		{name: "image metadata", change: `UPDATE images SET file_size = file_size + 1 WHERE id = 1`},
		{name: "image geometry", change: `UPDATE images SET canvas_x = canvas_x + 1 WHERE id = 1`},
		{name: "relationship row", change: `UPDATE relationships SET derived_image_id = 1 WHERE id = 1`},
		{name: "tag association row", change: `UPDATE image_tags SET tag_id = 2 WHERE image_id = 1`},
		{name: "NULL versus text", change: `UPDATE typed_values SET value = '' WHERE id = 1`},
		{name: "text versus blob", change: `UPDATE typed_values SET value = CAST(value AS BLOB) WHERE id = 2`},
		{name: "blob versus text", change: `UPDATE typed_values SET value = CAST(value AS TEXT) WHERE id = 3`},
		{name: "ordinary row", change: `DELETE FROM duplicate_rows WHERE rowid = (SELECT MIN(rowid) FROM duplicate_rows)`},
		{name: "schema definition", change: `CREATE INDEX added_after_snapshot ON images(file_path)`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dbPath := newSQLiteLogicalSnapshotFixture(t)
			before, err := snapshotSQLiteLogicalState(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			execSQLiteLogicalSnapshotFixture(t, dbPath, test.change)
			after, err := snapshotSQLiteLogicalState(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			if reflect.DeepEqual(before, after) {
				t.Fatal("logical snapshot did not detect the SQLite state change")
			}
		})
	}
}

func TestSQLiteLogicalSnapshotPreservesDuplicateRows(t *testing.T) {
	dbPath := newSQLiteLogicalSnapshotFixture(t)
	before, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	duplicates := before.Tables["duplicate_rows"].Rows
	if len(duplicates) != 2 || duplicates[0] != duplicates[1] {
		t.Fatalf("duplicate row multiset = %#v, want two equal rows", duplicates)
	}

	execSQLiteLogicalSnapshotFixture(t, dbPath, `INSERT INTO duplicate_rows(value) VALUES ('same')`)
	after, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Tables["duplicate_rows"].Rows) != 3 || reflect.DeepEqual(before, after) {
		t.Fatalf("snapshot did not preserve duplicate multiplicity: before=%#v after=%#v", before.Tables["duplicate_rows"].Rows, after.Tables["duplicate_rows"].Rows)
	}
}

func TestSQLiteRowEncodingPreservesTypesAndLengthBoundaries(t *testing.T) {
	encode := func(cells ...logicalSQLiteCell) string {
		t.Helper()
		encoded, err := encodeLogicalSQLiteRow(cells)
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	encoded := []string{
		encode(logicalSQLiteCell{StorageClass: "null", Value: nil}),
		encode(logicalSQLiteCell{StorageClass: "text", Value: ""}),
		encode(logicalSQLiteCell{StorageClass: "blob", Value: []byte{}}),
		encode(logicalSQLiteCell{StorageClass: "text", Value: "x"}),
		encode(logicalSQLiteCell{StorageClass: "blob", Value: []byte("x")}),
		encode(logicalSQLiteCell{StorageClass: "text", Value: "ab"}, logicalSQLiteCell{StorageClass: "text", Value: "c"}),
		encode(logicalSQLiteCell{StorageClass: "text", Value: "a"}, logicalSQLiteCell{StorageClass: "text", Value: "bc"}),
	}
	for left := range encoded {
		for right := left + 1; right < len(encoded); right++ {
			if encoded[left] == encoded[right] {
				t.Errorf("typed rows %d and %d have the same encoding", left, right)
			}
		}
	}
}

func TestSQLiteLogicalSnapshotQuotesIdentifiersAndRejectsMissingDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), `repo with spaces`, "snapshot.sqlite")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	execSQLiteLogicalSnapshotFixture(t, dbPath,
		`CREATE TABLE "select" ("quote""column" TEXT)`,
		`INSERT INTO "select" ("quote""column") VALUES ('quoted')`,
	)
	state, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Tables["select"].Rows) != 1 {
		t.Fatalf("quoted table rows = %#v", state.Tables["select"])
	}
	if !reflect.DeepEqual(state.Tables["select"].Columns, []string{`quote"column`}) {
		t.Fatalf("quoted table columns = %#v", state.Tables["select"].Columns)
	}

	missing := filepath.Join(t.TempDir(), "must-not-be-created.sqlite")
	if _, err := snapshotSQLiteLogicalState(missing); err == nil {
		t.Fatal("snapshot of a missing read-only database succeeded")
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only snapshot created the missing database: stat error=%v", err)
	}
}

func TestSQLiteLogicalSnapshotRejectsVirtualTables(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "virtual.sqlite")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	execSQLiteLogicalSnapshotFixture(t, dbPath, `CREATE VIRTUAL TABLE search USING fts5(content)`)
	if _, err := snapshotSQLiteLogicalState(dbPath); err == nil {
		t.Fatal("snapshot accepted an unsupported virtual table")
	}
}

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
		`CREATE TABLE typed_values (id INTEGER PRIMARY KEY, value)`,
		`CREATE INDEX idx_prompts_hash ON prompts(prompt_hash)`,
		`CREATE TRIGGER prompt_hash_noop AFTER UPDATE OF prompt_hash ON prompts BEGIN SELECT 1; END`,
		`INSERT INTO prompts(name, prompt_hash, text, negative, created_at) VALUES ('Named', 'hash-before', 'prompt', 'negative', '2020-01-02T00:00:00Z')`,
		`INSERT INTO images(file_path, prompt_id, file_size, content_hash, canvas_x, canvas_y, canvas_w, canvas_h) VALUES ('fixture.png', 1, 128, 'image-hash', 10.5, 20.25, 30.5, 40.25)`,
		`INSERT INTO relationships(source_image_id, derived_image_id) VALUES (1, 2)`,
		`INSERT INTO tags(name) VALUES ('one'), ('two')`,
		`INSERT INTO image_tags(image_id, tag_id) VALUES (1, 1)`,
		`INSERT INTO duplicate_rows(value) VALUES ('same'), ('same')`,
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
