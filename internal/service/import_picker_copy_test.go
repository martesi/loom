package service

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"loom/internal/store"
)

func TestPickerCopyProvenanceSurvivesReplayAndReopen(t *testing.T) {
	repoPath := t.TempDir()
	source := filepath.Join(t.TempDir(), "Picked.png")
	content := []byte("ordinary disposable Copy fixture")
	if err := os.WriteFile(source, content, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(content))
	ids, err := ImportPickedMedia(repoPath, []string{source})
	if err != nil || len(ids) != 1 {
		t.Fatalf("pick and copy: %v / %v", ids, err)
	}
	id := ids[0]
	state := func(undone bool) (string, string) {
		t.Helper()
		repo, err := store.Bootstrap(repoPath)
		if err != nil {
			t.Fatal(err)
		}
		defer repo.Close()
		var path, anchor, fingerprint, ownedDigest string
		var revision int64
		var pickerCopy, inactive bool
		err = repo.DB.QueryRow(`SELECT i.file_path, o.anchor_path, i.source_fingerprint, o.active_sha256, i.source_revision, o.picker_copy, i.import_undone
			FROM images i JOIN import_file_ownership o ON i.id = o.image_id WHERE i.id = ?`, id).
			Scan(&path, &anchor, &fingerprint, &ownedDigest, &revision, &pickerCopy, &inactive)
		if err != nil || !pickerCopy || inactive != undone || revision != 1 || fingerprint != digest || ownedDigest != digest {
			t.Fatalf("picker Copy state: inactive=%t want %t, provenance=%t revision=%d digest=%q ownership=%q: %v",
				inactive, undone, pickerCopy, revision, fingerprint, ownedDigest, err)
		}
		return path, anchor
	}
	active, anchor := state(false)
	outside, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.Stat(active)
	if err != nil || os.SameFile(outside, copied) {
		t.Fatalf("Copy did not publish independently of its original: %v", err)
	}
	anchorInfo, anchorErr := os.Stat(anchor)
	usesHardlinks := anchorErr == nil && os.SameFile(copied, anchorInfo)

	assertImportHistory(t, repoPath, false)
	undone, _ := state(true)
	if undone != anchor {
		t.Fatal("undo did not retain the inactive Copy at its private anchor")
	}
	expectAbsentImport(t, active)
	if usesHardlinks {
		if err := os.WriteFile(active, []byte("unrelated occupant"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertImportHistory(t, repoPath, true)
	redone, stillAnchor := state(false)
	if usesHardlinks {
		expectImportBytes(t, active, "unrelated occupant")
		if filepath.Base(redone) != "Picked (1).png" {
			t.Fatalf("redo lost its collision-safe published path: %s", filepath.Base(redone))
		}
	}
	expectImportBytes(t, redone, string(content))

	// A fresh process retires old Undo/Redo history but must retain provenance.
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestImportSessionBoundaryChild$")
	child.Env = append(os.Environ(), "LOOM_IMPORT_SESSION_REPO="+repoPath)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("reopen in a fresh process: %v\n%s", err, output)
	}
	reopened, retiredAnchor := state(false)
	if reopened != redone || retiredAnchor != "" {
		t.Fatal("fresh-process retirement changed the active Copy instead of only its history anchor")
	}
	expectAbsentImport(t, stillAnchor)
	if unchanged, err := os.ReadFile(source); err != nil || !bytes.Equal(content, unchanged) {
		t.Fatalf("picker history or reopen changed the original: %v", err)
	}
}

func TestNonPickerCopyDoesNotAcquireMyGoProvenance(t *testing.T) {
	repoPath := t.TempDir()
	source := filepath.Join(t.TempDir(), "Non-picker.png")
	if err := os.WriteFile(source, []byte("ordinary Non-picker Copy fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := importNativePaths(repoPath, []string{source}, importCopy, false, 0, 0)
	if err != nil || len(ids) != 1 {
		t.Fatalf("Non-picker Copy: %v / %v", ids, err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	var pickerCopy bool
	var fingerprint string
	var revision int64
	err = repo.DB.QueryRow(`SELECT o.picker_copy, COALESCE(i.source_fingerprint, ''), i.source_revision
		FROM images i JOIN import_file_ownership o ON i.id = o.image_id WHERE i.id = ?`, ids[0]).
		Scan(&pickerCopy, &fingerprint, &revision)
	if err != nil || pickerCopy || fingerprint != "" || revision != 0 {
		t.Fatalf("Non-picker Copy acquired MyGo provenance or changed its initial fingerprint: %t, %q, %d, %v", pickerCopy, fingerprint, revision, err)
	}
}
