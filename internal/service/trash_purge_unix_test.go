//go:build unix

package service

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPurgeDigestRejectsChangedNonregularDescriptor(t *testing.T) {
	dir := t.TempDir()
	leaf := filepath.Join(dir, "preview")
	if err := os.WriteFile(leaf, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	before, err := parent.Lstat("preview")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(leaf, leaf+".original"); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(leaf, 0o600); err != nil {
		t.Fatal(err)
	}
	if matchesRootedPurgeDigest(dir, parent, "preview", before, "fixture digest") {
		t.Fatal("digest check accepted a nonregular replacement")
	}
}

func TestPurgeConfirmedTrashNeverRemovesTrackedFIFO(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	if _, err := commitConfirmedTrash(repo, []TrashPurgeTarget{target}); err != nil {
		t.Fatal(err)
	}
	held := target.path + ".original"
	if err := os.Rename(target.path, held); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(target.path, 0o600); err != nil {
		t.Fatal(err)
	}
	if observed, err := observeTrashPurgeTarget(path, target.id, target.path, target.trashedAt); observed != nil || err == nil {
		t.Fatalf("confirmation authorized a FIFO: %v, %v", observed, err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil {
		t.Fatal("retry accepted a FIFO")
	}
	info, err := os.Lstat(target.path)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("tracked path no longer holds the FIFO: %v, %v", info, err)
	}
	assertFileContents(t, held, "fixture")
	assertPurgePending(t, path, ids[:1])
}
