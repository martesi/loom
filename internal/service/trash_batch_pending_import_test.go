package service

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestSelectedRestorePreservesPendingImportPublication(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:2]); err != nil {
		t.Fatal(err)
	}
	targets := selectedTrashFixtureTargets(t, repo, ids[:2])
	const batch = "interrupted-publication"
	target := filepath.Join(repo.Path, "1.png")
	anchor := filepath.Join(repo.Path, ".loom", "import-anchors", batch, "0")
	content := []byte("unpublished import")
	hash := fmt.Sprintf("%x", sha256.Sum256(content))
	if err := os.MkdirAll(filepath.Dir(anchor), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := createImportIntent(repo, batch, []ClipboardMedia{{Name: "1.png"}}, []string{target}, []string{anchor}, []string{hash}); err != nil {
		t.Fatal(err)
	}
	identity, err := writeImportStage(repo, batch, 0, anchor, content, hash)
	if err != nil {
		t.Fatal(err)
	}

	before := historySnapshot(t, repo)
	if err := SetSelectedAssetsTrashed(path, targets, false); !errors.Is(err, ErrTrashBatchImportPending) {
		t.Fatalf("restore should reject the complete batch before refilling the reserved destination: %v", err)
	}
	for i, selected := range targets {
		assertImageTrashState(t, repo, selected.ID, selected.Path, true, true)
		if current := readTrashTimestamp(t, repo, selected.ID); current == nil || *current != selected.TrashedAt {
			t.Fatal("batch changed the stored Trash timestamp")
		}
		assertFileContents(t, selected.Path, "fixture")
		if _, err := os.Lstat(filepath.Join(repo.Path, fmt.Sprintf("%d.png", i))); !os.IsNotExist(err) {
			t.Fatalf("batch moved a file before rejecting the reserved destination: %v", err)
		}
	}
	assertHistoryCountAndCursor(t, repo, 1, 1)
	if historySnapshot(t, repo) != before {
		t.Fatal("batch modified the existing history operation")
	}
	assertFileContents(t, anchor, string(content))
	var storedTarget, storedAnchor, storedIdentity, storedHash string
	var complete bool
	err = repo.DB.QueryRow(`SELECT target_path, anchor_path, file_identity, sha256, stage_complete
  FROM import_batch_intent_files WHERE batch_id = ?`, batch).
		Scan(&storedTarget, &storedAnchor, &storedIdentity, &storedHash, &complete)
	if err != nil || storedTarget != target || storedAnchor != anchor || storedIdentity != identity || storedHash != hash || !complete {
		t.Fatalf("batch changed the recoverable publication intent: %v", err)
	}

	if err := recoverImportIntents(repo); err != nil {
		t.Fatalf("recover interrupted publication explicitly: %v", err)
	}
	if _, err := os.Lstat(anchor); !os.IsNotExist(err) {
		t.Fatalf("recovery did not remove the staged import: %v", err)
	}
	if err := SetSelectedAssetsTrashed(path, targets, false); err != nil {
		t.Fatalf("restore after resolving the pending publication: %v", err)
	}
	assertFileContents(t, target, "fixture")
	assertHistoryCountAndCursor(t, repo, 2, 2)
}

func TestSelectedTrashPreservesPendingImportRedoHistory(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	const name, content, batch = "pending-redo.png", "imported bytes", "interrupted-redo"
	media := ClipboardMedia{Name: name, Data: base64.StdEncoding.EncodeToString([]byte(content))}
	imported, err := (&ImageService{}).ImportMedia(path, []ClipboardMedia{media}, false, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mustUndo(t, &UndoService{}, path, false)
	if _, err := repo.DB.Exec(`INSERT INTO import_batch_intents(batch_id, action, op_seq)
  SELECT ?, 'redo', seq FROM import_replay_refs WHERE image_id = ?`, batch, imported[0]); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repo.Path, name)
	if _, err := repo.DB.Exec(`INSERT INTO import_batch_intent_files
  (batch_id, ordinal, image_id, source_path, target_path, anchor_path, file_identity, sha256)
  SELECT ?, 0, image_id, anchor_path, ?, anchor_path, file_identity, sha256
  FROM import_file_ownership WHERE image_id = ?`, batch, target, imported[0]); err != nil {
		t.Fatal(err)
	}
	targets := selectedTrashFixtureTargets(t, repo, ids[:2])
	before := historySnapshot(t, repo)
	if err := SetSelectedAssetsTrashed(path, targets, true); !errors.Is(err, ErrTrashBatchImportPending) {
		t.Fatalf("nonoverlapping Trash should still preserve the pending redo: %v", err)
	}
	assertHistoryCountAndCursor(t, repo, 1, 0)
	if historySnapshot(t, repo) != before {
		t.Fatal("batch modified the pending replay history operation")
	}
	var seq int64
	if err := repo.DB.QueryRow(`SELECT op_seq FROM import_batch_intents WHERE batch_id = ? AND action = 'redo'`, batch).Scan(&seq); err != nil || seq != 1 {
		t.Fatalf("batch changed the pending replay reference: seq=%d err=%v", seq, err)
	}
	for _, selected := range targets {
		assertImageTrashState(t, repo, selected.ID, selected.Path, false, false)
		assertFileContents(t, selected.Path, "fixture")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("batch recovered the unrelated redo: %v", err)
	}
	if err := recoverImportIntents(repo); err != nil {
		t.Fatalf("recover intact redo explicitly: %v", err)
	}
	assertFileContents(t, target, content)
	assertHistoryCountAndCursor(t, repo, 1, 1)
}

func selectedTrashFixtureTargets(t *testing.T, repo *store.Repo, ids []int64) []TrashBatchTarget {
	t.Helper()
	var targets []TrashBatchTarget
	for _, id := range ids {
		img, err := repo.GetImageByID(id)
		if err != nil {
			t.Fatal(err)
		}
		targets = append(targets, TrashBatchTarget{ID: id, Path: img.FilePath, TrashedAt: img.TrashedAt,
			SourceRevision: img.SourceRevision, Archived: img.Archived})
	}
	return targets
}
