package service

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"loom/internal/store"
)

func TestStageClipboardCopyConfinesAndCleansOwnedFiles(t *testing.T) {
	repoPath, staging := t.TempDir(), t.TempDir()
	path := filepath.Join(repoPath, "Original file.png")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(repoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	if _, err := repo.ScanAndRegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("fixture media: %+v (%v)", images, err)
	}
	offer, err := StageClipboardCopy(repoPath, []int64{images[0].ID}, staging)
	if err != nil || len(offer.Files) != 1 || filepath.Base(offer.Files[0]) != filepath.Base(path) {
		t.Fatalf("native clipboard offer: %+v (%v)", offer, err)
	}
	if b, err := os.ReadFile(offer.Files[0]); err != nil || !bytes.Equal(b, []byte("original")) {
		t.Fatalf("detached clipboard bytes: %q (%v)", b, err)
	}
	outside := filepath.Join(t.TempDir(), "Outside.png")
	if err := os.WriteFile(outside, []byte("not in the repository"), 0o600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(repoPath, "External alias.png")
	if err := os.Symlink(outside, alias); err == nil {
		if _, err := repo.DB.Exec("UPDATE images SET file_path = ? WHERE id = ?", alias, images[0].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := StageClipboardCopy(repoPath, []int64{images[0].ID}, staging); err == nil {
			t.Fatal("clipboard copy followed an escaping repository symlink")
		}
	}
	if _, err := repo.DB.Exec("UPDATE images SET file_path = ? WHERE id = ?", outside, images[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := StageClipboardCopy(repoPath, []int64{images[0].ID}, staging); err == nil {
		t.Fatal("clipboard copy accepted a record outside the repository")
	}
	foreign := filepath.Join(staging, "copy-unowned")
	if err := os.Mkdir(foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-2 * clipboardStageRetention)
	for _, dir := range []string{offer.Directory, foreign} {
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := PruneClipboardCopies(staging, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(offer.Directory); !os.IsNotExist(err) {
		t.Fatalf("expired owned staging was not removed: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("cleanup removed an unowned directory: %v", err)
	}
}
