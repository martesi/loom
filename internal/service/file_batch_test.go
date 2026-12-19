package service

import (
	"bytes"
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

// Arm only after the target is published. The first verification read must
// succeed; cancel at the following read boundary without relying on timing.
type cancelDuringImportDigest struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (ctx *cancelDuringImportDigest) Err() error {
	if ctx.remaining > 0 {
		ctx.remaining--
		if ctx.remaining == 0 {
			ctx.cancel()
		}
	}
	return ctx.Context.Err()
}

func TestNativeFileBatchCancelDuringPublishedDigest(t *testing.T) {
	root, sources := t.TempDir(), t.TempDir()
	source := filepath.Join(sources, "larger.png")
	original := bytes.Repeat([]byte("preserve me"), 1<<17)
	if err := os.WriteFile(source, original, 0o600); err != nil {
		t.Fatal(err)
	}
	base, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &cancelDuringImportDigest{Context: base, cancel: cancel}
	buf := make([]byte, fileBatchBufferBytes)
	snapshot, err := snapshotNativeCopySource(ctx, source, buf)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := importPreparedBatchContext(ctx, root, nil, []nativeImportSource{snapshot}, importCopy, false, 0, 0, importCopyPicker, os.Symlink, func(anchor, target string) error {
		if err := os.Link(anchor, target); err != nil {
			return err
		}
		ctx.remaining = 3 // before validation, before first read, before second read
		return nil
	}, buf, nil)
	if !errors.Is(err, context.Canceled) || len(ids) != 0 {
		t.Fatalf("canceled digest = %v / %v", ids, err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.Base(source))); !os.IsNotExist(err) {
		t.Fatalf("canceled digest left a published file: %v", err)
	}
	if data, err := os.ReadFile(source); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("canceled digest altered source: %v", err)
	}
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	for _, table := range []string{"images", "import_batch_intents", "import_replay_refs"} {
		var count int
		if err := repo.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("rollback left %d rows in %s: %v", count, table, err)
		}
	}
}

func TestImportFileDigestChecksCancelBetweenReads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(path, bytes.Repeat([]byte{'x'}, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	base, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx := &cancelDuringImportDigest{Context: base, cancel: cancel, remaining: 2}
	if digest, err := hashImportFileContext(ctx, path); err != context.Canceled || digest != "" {
		t.Fatalf("interrupted digest = %q / %v", digest, err)
	}
}
