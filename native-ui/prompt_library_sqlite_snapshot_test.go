package nativeui

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestSQLiteLogicalSnapshotIncludesSchemaAndSequence(t *testing.T) {
	dbPath := newSQLiteLogicalSnapshotFixture(t)
	state, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"prompts", "images", "relationships", "tags", "image_tags", "sqlite_sequence", "without_rowid_rows"} {
		if _, found := state.Tables[table]; !found {
			t.Errorf("snapshot omitted table %q", table)
		}
	}
	withoutRowID := state.Tables["without_rowid_rows"]
	if !reflect.DeepEqual(withoutRowID.Columns, []string{"key", "value"}) || len(withoutRowID.Rows) != 1 {
		t.Errorf("WITHOUT ROWID table snapshot = %#v", withoutRowID)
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
		{name: "sqlite sequence only", change: `UPDATE sqlite_sequence SET seq = seq + 1 WHERE name = 'prompts'`},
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
		encode(logicalSQLiteCell{StorageClass: "real", Value: math.Copysign(0, -1)}),
		encode(logicalSQLiteCell{StorageClass: "real", Value: float64(0)}),
		encode(logicalSQLiteCell{StorageClass: "real", Value: math.Inf(1)}),
		encode(logicalSQLiteCell{StorageClass: "real", Value: math.NaN()}),
	}
	for left := range encoded {
		for right := left + 1; right < len(encoded); right++ {
			if encoded[left] == encoded[right] {
				t.Errorf("typed rows %d and %d have the same encoding", left, right)
			}
		}
	}
}

func TestSQLiteTypedValueRejectsUnexpectedClassesAndDriverTypes(t *testing.T) {
	for _, test := range []struct {
		name  string
		class any
		value any
	}{
		{name: "unexpected class", class: "decimal", value: []byte("1.2")},
		{name: "non-text typeof", class: int64(1), value: int64(1)},
		{name: "wrong integer result", class: "integer", value: int32(1)},
		{name: "wrong real result", class: "real", value: int64(1)},
		{name: "wrong text result", class: "text", value: "text"},
		{name: "wrong blob result", class: "blob", value: "text"},
		{name: "unexpected null payload", class: "null", value: int64(1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := logicalSQLiteCellFromTypedValue(test.class, test.value); err == nil {
				t.Fatalf("accepted unexpected typeof/value pair (%T %v, %T %v)", test.class, test.class, test.value, test.value)
			}
		})
	}
}

func TestSQLiteLogicalSnapshotQuotesIdentifiersAndRejectsMissingDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), `repo with spaces`, "snapshot.sqlite")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	execSQLiteLogicalSnapshotFixture(t, dbPath,
		`CREATE TABLE prompts (id INTEGER PRIMARY KEY)`,
		`INSERT INTO prompts VALUES (1)`,
		`CREATE TABLE "select" ("quote""column" TEXT)`,
		`INSERT INTO "select" ("quote""column") VALUES ('quoted')`,
		`CREATE TABLE "odd""; DROP TABLE prompts; --" ("col"" FROM prompts; --" TEXT)`,
		`INSERT INTO "odd""; DROP TABLE prompts; --" ("col"" FROM prompts; --") VALUES ('still data')`,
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
	const sqlLookingTable = `odd"; DROP TABLE prompts; --`
	const sqlLookingColumn = `col" FROM prompts; --`
	if len(state.Tables[sqlLookingTable].Rows) != 1 || !reflect.DeepEqual(state.Tables[sqlLookingTable].Columns, []string{sqlLookingColumn}) {
		t.Fatalf("SQL-looking identifier snapshot = %#v", state.Tables[sqlLookingTable])
	}
	if _, found := state.Tables["prompts"]; !found {
		t.Fatal("SQL-looking identifier changed or hid the prompts table")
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

func TestSQLiteLogicalSnapshotRejectsGeneratedColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "generated.sqlite")
	execSQLiteLogicalSnapshotFixture(t, dbPath,
		`CREATE TABLE generated_values (source TEXT, derived TEXT GENERATED ALWAYS AS (source || '!') STORED)`,
	)
	if _, err := snapshotSQLiteLogicalState(dbPath); err == nil || !strings.Contains(err.Error(), "generated or hidden") {
		t.Fatalf("generated column snapshot error = %v, want explicit unsupported-column error", err)
	}
}

func TestSQLiteLogicalSnapshotRejectsTooWideTables(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "too-wide.sqlite")
	var definition strings.Builder
	definition.WriteString(`CREATE TABLE too_wide (`)
	for index := 0; index <= maxLogicalSQLiteSnapshotColumns; index++ {
		if index > 0 {
			definition.WriteString(", ")
		}
		fmt.Fprintf(&definition, `"column_%d" TEXT`, index)
	}
	definition.WriteByte(')')
	execSQLiteLogicalSnapshotFixture(t, dbPath, definition.String())
	if _, err := snapshotSQLiteLogicalState(dbPath); err == nil || !strings.Contains(err.Error(), "snapshot limit") {
		t.Fatalf("too-wide table snapshot error = %v, want explicit width-limit error", err)
	}
}

func TestSQLiteLogicalSnapshotPreservesDeclaredDateStorage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "declared-dates.sqlite")
	execSQLiteLogicalSnapshotFixture(t, dbPath,
		`CREATE TABLE declared_dates (id INTEGER PRIMARY KEY, date_value DATE, datetime_value DATETIME, timestamp_value TIMESTAMP)`,
		`INSERT INTO declared_dates VALUES (1, '2024-02-03', '2024-03-04 05:06:07', '2024-03-04 05:06:07')`,
		`INSERT INTO declared_dates VALUES (2, 'not-a-date', 'no-clock', 'no-stamp')`,
		`INSERT INTO declared_dates VALUES (3, 42, 42, '2024-03-04T05:06:07Z')`,
		`INSERT INTO declared_dates VALUES (4, 42, 42, 42)`,
		`INSERT INTO declared_dates VALUES (5, NULL, NULL, NULL)`,
	)

	parsedFirst := readDeclaredSQLiteDateRow(t, dbPath, 1)
	parsedSecond := readDeclaredSQLiteDateRow(t, dbPath, 2)
	parsedEquivalent := readDeclaredSQLiteDateRow(t, dbPath, 3)
	if _, ok := parsedFirst[0].(time.Time); !ok {
		t.Fatalf("pinned driver DATE conversion = %T (%v), want time.Time", parsedFirst[0], parsedFirst[0])
	}
	if _, ok := parsedFirst[1].(time.Time); !ok {
		t.Fatalf("pinned driver DATETIME conversion = %T (%v), want time.Time", parsedFirst[1], parsedFirst[1])
	}
	firstTime, firstOK := parsedFirst[2].(time.Time)
	equivalentTime, equivalentOK := parsedEquivalent[2].(time.Time)
	if !firstOK || !equivalentOK || !firstTime.Equal(equivalentTime) {
		t.Fatalf("pinned driver timestamp spellings = (%T %v, %T %v), want equal parsed instants", parsedFirst[2], parsedFirst[2], parsedEquivalent[2], parsedEquivalent[2])
	}
	if value, ok := parsedSecond[0].(string); !ok || value != "not-a-date" {
		t.Fatalf("unparseable declared DATE = %T (%v), want original text", parsedSecond[0], parsedSecond[0])
	}
	if value, ok := parsedSecond[1].(string); !ok || value != "no-clock" {
		t.Fatalf("unparseable declared DATETIME = %T (%v), want original text", parsedSecond[1], parsedSecond[1])
	}
	if value, ok := parsedSecond[2].(string); !ok || value != "no-stamp" {
		t.Fatalf("unparseable declared TIMESTAMP = %T (%v), want original text", parsedSecond[2], parsedSecond[2])
	}
	for index, value := range parsedEquivalent[:2] {
		if stored, ok := value.(int64); !ok || stored != 42 {
			t.Fatalf("non-text declared date value %d = %T (%v), want integer 42", index, value, value)
		}
	}
	parsedNonText := readDeclaredSQLiteDateRow(t, dbPath, 4)
	for index, value := range parsedNonText {
		if stored, ok := value.(int64); !ok || stored != 42 {
			t.Fatalf("non-text declared date value %d = %T (%v), want integer 42", index, value, value)
		}
	}
	parsedNull := readDeclaredSQLiteDateRow(t, dbPath, 5)
	if parsedNull[0] != nil || parsedNull[1] != nil || parsedNull[2] != nil {
		t.Fatalf("declared-type NULL values = %#v, want NULLs", parsedNull)
	}

	before, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	execSQLiteLogicalSnapshotFixture(t, dbPath, `UPDATE declared_dates SET timestamp_value = '2024-03-04T05:06:07Z' WHERE id = 1`)
	parsedChanged := readDeclaredSQLiteDateRow(t, dbPath, 1)
	changedTime, ok := parsedChanged[2].(time.Time)
	if !ok || !changedTime.Equal(equivalentTime) {
		t.Fatalf("changed timestamp spelling = %T (%v), want the same parsed instant", parsedChanged[2], parsedChanged[2])
	}
	after, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(before, after) {
		t.Fatal("logical snapshot missed a changed TIMESTAMP spelling with the same parsed instant")
	}
}

func TestSQLiteLogicalSnapshotHandlesRawStorageClassesAndFloatRoundTrips(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "storage-classes.sqlite")
	execSQLiteLogicalSnapshotFixture(t, dbPath,
		`CREATE TABLE raw_values (id INTEGER PRIMARY KEY, value)`,
		`INSERT INTO raw_values VALUES (1, NULL)`,
		`INSERT INTO raw_values VALUES (2, 17)`,
		`INSERT INTO raw_values VALUES (3, 1.25)`,
		`INSERT INTO raw_values VALUES (4, 'a' || char(0) || 'b')`,
		`INSERT INTO raw_values VALUES (5, CAST(X'80FF00' AS TEXT))`,
		`INSERT INTO raw_values VALUES (6, X'80FF00')`,
		`INSERT INTO raw_values VALUES (7, 1e999)`,
	)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for id, value := range []float64{math.Copysign(0, -1), math.NaN()} {
		if _, err := db.Exec(`INSERT INTO raw_values(id, value) VALUES (?, ?)`, id+8, value); err != nil {
			_ = db.Close()
			t.Fatalf("insert float edge case %d: %v", id, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	expectedClasses := []string{"null", "integer", "real", "text", "text", "blob", "real"}
	for index, expected := range expectedClasses {
		class, value := readSQLiteStorageClass(t, dbPath, int64(index+1))
		if class != expected {
			t.Fatalf("SQLite storage class for row %d = %q (%T), want %q", index+1, class, value, expected)
		}
	}
	finiteClass, finiteValue := readSQLiteStorageClass(t, dbPath, 3)
	if finiteClass != "real" || finiteValue != float64(1.25) {
		t.Fatalf("finite REAL round trip = %q (%T %v)", finiteClass, finiteValue, finiteValue)
	}
	infinityClass, infinityValue := readSQLiteStorageClass(t, dbPath, 7)
	infinity, infinityIsFloat := infinityValue.(float64)
	if infinityClass != "real" || !infinityIsFloat || !math.IsInf(infinity, 1) {
		t.Fatalf("positive infinity round trip = %q (%T %v)", infinityClass, infinityValue, infinityValue)
	}
	for id, expected := range map[int64]string{4: "610062", 5: "80FF00", 6: "80FF00"} {
		if got := readSQLiteStorageHex(t, dbPath, id); got != expected {
			t.Fatalf("SQLite raw bytes for row %d = %q, want %q", id, got, expected)
		}
	}
	zeroClass, zeroValue := readSQLiteStorageClass(t, dbPath, 8)
	switch zeroClass {
	case "integer":
		if zeroValue != int64(0) {
			t.Fatalf("negative-zero SQLite integer round trip = %T %v", zeroValue, zeroValue)
		}
		t.Log("SQLite normalized bound negative zero to INTEGER 0; no REAL sign-bit comparison applies")
	case "real":
		zero, ok := zeroValue.(float64)
		if !ok || zero != 0 {
			t.Fatalf("negative-zero SQLite REAL round trip = %T %v", zeroValue, zeroValue)
		}
		if !math.Signbit(zero) {
			t.Fatal("pinned SQLite round trip did not retain the negative-zero sign")
		}
		t.Log("SQLite retained negative-zero sign")
	default:
		t.Fatalf("negative-zero SQLite round-trip class = %q (%T)", zeroClass, zeroValue)
	}
	nanClass, nanValue := readSQLiteStorageClass(t, dbPath, 9)
	switch nanClass {
	case "null":
		if nanValue != nil {
			t.Fatalf("NaN normalized to NULL but driver returned %T %v", nanValue, nanValue)
		}
		t.Log("SQLite normalized NaN to NULL")
	case "real":
		value, ok := nanValue.(float64)
		if !ok || !math.IsNaN(value) {
			t.Fatalf("NaN SQLite REAL round trip = %T %v", nanValue, nanValue)
		}
		t.Log("SQLite retained NaN as REAL")
	default:
		t.Fatalf("NaN SQLite round-trip class = %q (%T)", nanClass, nanValue)
	}

	before, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatalf("snapshot raw SQLite storage classes: %v", err)
	}
	again, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, again) {
		t.Fatal("repeated read-only snapshots of raw storage classes differ")
	}
	afterZero := before
	if zeroClass == "real" {
		execSQLiteLogicalSnapshotFixture(t, dbPath, `UPDATE raw_values SET value = 0.0 WHERE id = 8`)
		positiveZeroClass, positiveZeroValue := readSQLiteStorageClass(t, dbPath, 8)
		positiveZero, ok := positiveZeroValue.(float64)
		if positiveZeroClass == "real" && ok && positiveZero == 0 && !math.Signbit(positiveZero) {
			afterZero, err = snapshotSQLiteLogicalState(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			if reflect.DeepEqual(before, afterZero) {
				t.Fatal("snapshot missed a REAL negative-zero to positive-zero bit change")
			}
		} else if positiveZeroClass == "integer" && positiveZeroValue == int64(0) {
			afterZero, err = snapshotSQLiteLogicalState(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Log("SQLite normalized positive zero to INTEGER 0; no REAL sign-bit comparison applies")
		} else {
			t.Fatalf("positive-zero SQLite round trip = %q (%T %v)", positiveZeroClass, positiveZeroValue, positiveZeroValue)
		}
	}
	execSQLiteLogicalSnapshotFixture(t, dbPath, `UPDATE raw_values SET value = CAST(X'80FF01' AS TEXT) WHERE id = 5`)
	after, err := snapshotSQLiteLogicalState(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(afterZero, after) {
		t.Fatal("snapshot missed invalid-UTF8 text byte changes")
	}
}

func readDeclaredSQLiteDateRow(t *testing.T, dbPath string, id int64) []any {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close declared-date reader: %v", err)
		}
	}()
	values := make([]any, 3)
	targets := []any{&values[0], &values[1], &values[2]}
	if err := db.QueryRow(`SELECT date_value, datetime_value, timestamp_value FROM declared_dates WHERE id = ?`, id).Scan(targets...); err != nil {
		t.Fatalf("read declared-date row %d: %v", id, err)
	}
	return values
}

func readSQLiteStorageClass(t *testing.T, dbPath string, id int64) (string, any) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close SQLite storage-class reader: %v", err)
		}
	}()
	var class string
	var value any
	if err := db.QueryRow(`SELECT typeof(value), value FROM raw_values WHERE id = ?`, id).Scan(&class, &value); err != nil {
		t.Fatalf("read SQLite storage class for row %d: %v", id, err)
	}
	return class, value
}

func readSQLiteStorageHex(t *testing.T, dbPath string, id int64) string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close SQLite raw-bytes reader: %v", err)
		}
	}()
	var value string
	if err := db.QueryRow(`SELECT hex(CAST(value AS BLOB)) FROM raw_values WHERE id = ?`, id).Scan(&value); err != nil {
		t.Fatalf("read SQLite raw bytes for row %d: %v", id, err)
	}
	return value
}
