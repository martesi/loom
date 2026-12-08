package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenReadOnlyNeverCreatesOrUpdatesCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample catalog.sqlite")
	if conn, err := OpenReadOnly(t.Context(), path); err == nil {
		conn.Close()
		t.Fatal("read-only open created a missing database")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("missing read-only catalog changed: %v", err)
	}
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var count int
	if err := reader.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil || count == 0 {
		t.Fatalf("read-only catalog was not readable: %d, %v", count, err)
	}
	if _, err := reader.Exec("DELETE FROM schema_migrations"); err == nil {
		t.Fatal("read-only catalog admitted a mutation")
	}
}
