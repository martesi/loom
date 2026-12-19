package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestNativeFileBatchPasteDropAndClipboardCopyAboveSelectionCap(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := range 101 {
		path := filepath.Join(dir, fmt.Sprintf("asset-%d.png", i))
		if err := os.WriteFile(path, []byte("original bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	root, stage := t.TempDir(), t.TempDir()
	for _, run := range []func(string, []string, bool, float64, float64) ([]int64, error){ImportDroppedMedia, ImportClipboardFiles} {
		ids, err := run(root, paths, false, 0, 0)
		if err != nil || len(ids) != len(paths) {
			t.Fatalf("import %d paths = %d IDs / %v", len(paths), len(ids), err)
		}
		offer, err := StageClipboardCopy(root, ids, stage)
		if err != nil || len(offer.Files) != len(paths) {
			t.Fatalf("copy %d paths = %d files / %v", len(paths), len(offer.Files), err)
		}
		if _, err := (&UndoService{}).Undo(root); err != nil {
			t.Fatal(err)
		}
		repo, err := store.Bootstrap(root)
		if err != nil {
			t.Fatal(err)
		}
		list, listErr := repo.ListImages()
		repo.Close()
		if listErr != nil || len(list) != 0 {
			t.Fatalf("single undo left %d files / %v", len(list), listErr)
		}
	}
}

func TestNativeFileBatchCancelRollsBackImport(t *testing.T) {
	root, sources := t.TempDir(), t.TempDir()
	var paths []string
	for _, name := range []string{"first.png", "second.png"} {
		path := filepath.Join(sources, name)
		if err := os.WriteFile(path, []byte("preserve me"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ids, err := ImportDroppedMediaContext(ctx, root, paths, false, 0, 0, func(progress FileBatchProgress) {
		if progress.Phase == "Importing" && progress.Done == 1 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || len(ids) != 0 {
		t.Fatalf("canceled import = %v / %v", ids, err)
	}
	for _, path := range paths {
		if _, err := os.Stat(filepath.Join(root, filepath.Base(path))); !os.IsNotExist(err) {
			t.Fatalf("canceled import left a published file: %v", err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "preserve me" {
			t.Fatalf("canceled import altered a source: %q / %v", data, err)
		}
	}
}
