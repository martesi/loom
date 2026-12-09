//go:build linux || windows

package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLightboxOriginalPublishesHeldFileWithoutReplacing(t *testing.T) {
	dir := t.TempDir()
	held, err := os.OpenFile(filepath.Join(dir, "staged"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := held.WriteString("original bytes"); err != nil {
		t.Fatal(err)
	}
	parent, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	const leaf = "export.png"
	if err := publishLightboxExport(held, parent, leaf); err != nil {
		t.Fatal(err)
	}
	source, sourceErr := held.Stat()
	savedPath := filepath.Join(dir, leaf)
	saved, saveErr := os.Stat(savedPath)
	if sourceErr != nil || saveErr != nil || !os.SameFile(source, saved) {
		t.Fatalf("published destination does not identify the held file: %v / %v", sourceErr, saveErr)
	}
	if err := publishLightboxExport(held, parent, leaf); !errors.Is(err, os.ErrExist) {
		t.Fatalf("publication did not refuse an existing name: %v", err)
	}
	if got, err := os.ReadFile(savedPath); err != nil || string(got) != "original bytes" {
		t.Fatalf("published bytes = %q / %v", got, err)
	}
}
