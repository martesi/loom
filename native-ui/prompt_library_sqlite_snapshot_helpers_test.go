package nativeui

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

type logicalSQLiteState struct {
	Schema []logicalSQLiteSchemaObject
	Tables map[string]logicalSQLiteTable
}

type logicalSQLiteSchemaObject struct {
	Type      string
	Name      string
	TableName string
	SQL       *string
}

type logicalSQLiteTable struct {
	Columns []string
	Rows    []string
}

type logicalSQLiteCell struct {
	StorageClass string
	Value        any
}

// snapshotSQLiteLogicalState reads the populated test repository without
// invoking Bootstrap. One read-only transaction keeps the schema and every
// table at the same SQLite snapshot boundary.
func snapshotSQLiteLogicalState(path string) (state logicalSQLiteState, retErr error) {
	db, err := sql.Open("sqlite", readOnlySQLiteFileURI(path))
	if err != nil {
		return logicalSQLiteState{}, fmt.Errorf("open SQLite snapshot read-only: %w", err)
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if err := db.Close(); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close SQLite snapshot database: %w", err))
		}
	}()

	ctx := context.Background()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return logicalSQLiteState{}, fmt.Errorf("begin read-only SQLite snapshot: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			retErr = errors.Join(retErr, fmt.Errorf("roll back SQLite snapshot: %w", err))
		}
	}()

	state = logicalSQLiteState{Tables: make(map[string]logicalSQLiteTable)}
	state.Schema, err = readLogicalSQLiteSchema(ctx, tx)
	if err != nil {
		return logicalSQLiteState{}, err
	}
	tables, err := readLogicalSQLiteTableNames(ctx, tx)
	if err != nil {
		return logicalSQLiteState{}, err
	}
	for _, name := range tables {
		table, err := readLogicalSQLiteTable(ctx, tx, name)
		if err != nil {
			return logicalSQLiteState{}, err
		}
		state.Tables[name] = table
	}
	if err := tx.Commit(); err != nil {
		return logicalSQLiteState{}, fmt.Errorf("commit read-only SQLite snapshot: %w", err)
	}
	committed = true
	return state, nil
}

func readLogicalSQLiteSchema(ctx context.Context, tx *sql.Tx) (objects []logicalSQLiteSchemaObject, retErr error) {
	rows, err := tx.QueryContext(ctx, `SELECT type, name, tbl_name, sql FROM main.sqlite_schema ORDER BY type, name, tbl_name`)
	if err != nil {
		return nil, fmt.Errorf("query SQLite schema: %w", err)
	}
	defer closeLogicalSQLiteRows(rows, "SQLite schema", &retErr)

	for rows.Next() {
		var object logicalSQLiteSchemaObject
		var definition sql.NullString
		if err := rows.Scan(&object.Type, &object.Name, &object.TableName, &definition); err != nil {
			return nil, fmt.Errorf("scan SQLite schema object: %w", err)
		}
		switch object.Type {
		case "table", "index", "trigger", "view":
		default:
			return nil, fmt.Errorf("unsupported SQLite schema object type %q for %q", object.Type, object.Name)
		}
		if definition.Valid {
			definitionText := definition.String
			object.SQL = &definitionText
			if object.Type == "table" && isSQLiteVirtualTableDefinition(definitionText) {
				return nil, fmt.Errorf("unsupported SQLite virtual table %q", object.Name)
			}
		}
		objects = append(objects, object)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read SQLite schema: %w", err)
	}
	return objects, nil
}

func isSQLiteVirtualTableDefinition(definition string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(definition)), "CREATE VIRTUAL TABLE")
}

func readLogicalSQLiteTableNames(ctx context.Context, tx *sql.Tx) (tables []string, retErr error) {
	rows, err := tx.QueryContext(ctx, `PRAGMA main.table_list`)
	if err != nil {
		return nil, fmt.Errorf("list SQLite tables: %w", err)
	}
	defer closeLogicalSQLiteRows(rows, "SQLite table list", &retErr)

	for rows.Next() {
		var schema, name, kind string
		var columns, withoutRowID, strict int
		if err := rows.Scan(&schema, &name, &kind, &columns, &withoutRowID, &strict); err != nil {
			return nil, fmt.Errorf("scan SQLite table list: %w", err)
		}
		if schema != "main" {
			continue
		}
		switch kind {
		case "table":
			// The schema catalog is represented separately. sqlite_sequence is
			// intentionally included because its allocation state is persistent.
			if name != "sqlite_schema" && name != "sqlite_master" {
				tables = append(tables, name)
			}
		case "view":
		case "virtual", "shadow":
			return nil, fmt.Errorf("unsupported SQLite %s table %q", kind, name)
		default:
			return nil, fmt.Errorf("unsupported SQLite table kind %q for %q", kind, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read SQLite table list: %w", err)
	}
	sort.Strings(tables)
	return tables, nil
}

func readLogicalSQLiteTable(ctx context.Context, tx *sql.Tx, name string) (table logicalSQLiteTable, retErr error) {
	quotedName := quoteSQLiteIdentifier(name)
	rows, err := tx.QueryContext(ctx, `SELECT * FROM `+quotedName+` LIMIT 0`)
	if err != nil {
		return logicalSQLiteTable{}, fmt.Errorf("inspect SQLite table %q columns: %w", name, err)
	}
	columns, columnsErr := rows.Columns()
	closeErr := rows.Close()
	if columnsErr != nil || closeErr != nil {
		var queryErrs []error
		if columnsErr != nil {
			queryErrs = append(queryErrs, fmt.Errorf("read SQLite table %q columns: %w", name, columnsErr))
		}
		if closeErr != nil {
			queryErrs = append(queryErrs, fmt.Errorf("close SQLite table %q column query: %w", name, closeErr))
		}
		return logicalSQLiteTable{}, errors.Join(queryErrs...)
	}
	if len(columns) == 0 {
		return logicalSQLiteTable{}, fmt.Errorf("SQLite table %q has no readable columns", name)
	}
	table.Columns = append([]string(nil), columns...)

	rows, err = tx.QueryContext(ctx, `SELECT * FROM `+quotedName)
	if err != nil {
		return logicalSQLiteTable{}, fmt.Errorf("query SQLite table %q: %w", name, err)
	}
	defer closeLogicalSQLiteRows(rows, "SQLite table "+name, &retErr)
	for rows.Next() {
		values := make([]any, len(columns))
		scanTargets := make([]any, len(values))
		for index := range values {
			scanTargets[index] = &values[index]
		}
		if err := rows.Scan(scanTargets...); err != nil {
			return logicalSQLiteTable{}, fmt.Errorf("scan SQLite table %q row: %w", name, err)
		}
		cells := make([]logicalSQLiteCell, len(values))
		for index, value := range values {
			cell, err := logicalSQLiteCellFromValue(value)
			if err != nil {
				return logicalSQLiteTable{}, fmt.Errorf("encode SQLite table %q column %q: %w", name, columns[index], err)
			}
			cells[index] = cell
		}
		encoded, err := encodeLogicalSQLiteRow(cells)
		if err != nil {
			return logicalSQLiteTable{}, fmt.Errorf("encode SQLite table %q row: %w", name, err)
		}
		table.Rows = append(table.Rows, encoded)
	}
	if err := rows.Err(); err != nil {
		return logicalSQLiteTable{}, fmt.Errorf("read SQLite table %q rows: %w", name, err)
	}
	sort.Strings(table.Rows)
	return table, nil
}

func logicalSQLiteCellFromValue(value any) (logicalSQLiteCell, error) {
	switch value := value.(type) {
	case nil:
		return logicalSQLiteCell{StorageClass: "null"}, nil
	case int64:
		return logicalSQLiteCell{StorageClass: "integer", Value: value}, nil
	case float64:
		return logicalSQLiteCell{StorageClass: "real", Value: value}, nil
	case string:
		return logicalSQLiteCell{StorageClass: "text", Value: value}, nil
	case []byte:
		return logicalSQLiteCell{StorageClass: "blob", Value: value}, nil
	default:
		return logicalSQLiteCell{}, fmt.Errorf("unsupported SQLite driver value type %T", value)
	}
}

func encodeLogicalSQLiteRow(cells []logicalSQLiteCell) (string, error) {
	encoded := make([]byte, 8)
	binary.BigEndian.PutUint64(encoded, uint64(len(cells)))
	for _, cell := range cells {
		var tag byte
		var payload []byte
		switch cell.StorageClass {
		case "null":
			tag = 'n'
			if cell.Value != nil {
				return "", fmt.Errorf("NULL cell has value %T", cell.Value)
			}
		case "integer":
			tag = 'i'
			value, ok := cell.Value.(int64)
			if !ok {
				return "", fmt.Errorf("INTEGER cell has value %T", cell.Value)
			}
			payload = make([]byte, 8)
			binary.BigEndian.PutUint64(payload, uint64(value))
		case "real":
			tag = 'r'
			value, ok := cell.Value.(float64)
			if !ok {
				return "", fmt.Errorf("REAL cell has value %T", cell.Value)
			}
			payload = make([]byte, 8)
			binary.BigEndian.PutUint64(payload, math.Float64bits(value))
		case "text":
			tag = 't'
			switch value := cell.Value.(type) {
			case string:
				payload = []byte(value)
			case []byte:
				payload = append([]byte(nil), value...)
			default:
				return "", fmt.Errorf("TEXT cell has value %T", cell.Value)
			}
		case "blob":
			tag = 'b'
			value, ok := cell.Value.([]byte)
			if !ok {
				return "", fmt.Errorf("BLOB cell has value %T", cell.Value)
			}
			payload = append([]byte(nil), value...)
		default:
			return "", fmt.Errorf("unsupported SQLite storage class %q", cell.StorageClass)
		}
		encoded = append(encoded, tag)
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		encoded = append(encoded, length...)
		encoded = append(encoded, payload...)
	}
	return string(encoded), nil
}

func quoteSQLiteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func closeLogicalSQLiteRows(rows *sql.Rows, description string, resultErr *error) {
	if err := rows.Close(); err != nil {
		*resultErr = errors.Join(*resultErr, fmt.Errorf("close %s rows: %w", description, err))
	}
}
