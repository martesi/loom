package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPurgeConfirmedTrashRefusesEquivalentLiveSourceClaim(t *testing.T) {
	path, repo, ids := graphFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	if _, err := commitConfirmedTrash(repo, []TrashPurgeTarget{target}); err != nil {
		t.Fatal(err)
	}

	alias := filepath.Join(path, "independent-catalog-spelling.png")
	if runtime.GOOS == "windows" {
		alias = filepath.Join(filepath.Dir(target.path), strings.ToUpper(filepath.Base(target.path)))
	} else if err := os.Link(target.path, alias); err != nil {
		t.Fatal(err)
	}
	if alias == target.path {
		t.Fatal("fixture must use a distinct catalog spelling")
	}
	assertFileContents(t, alias, "fixture")
	// A second spelling or hardlink claims the same live inode.
	if _, err := repo.DB.Exec("INSERT INTO images(file_path) VALUES (?)", alias); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "current asset claims") {
		t.Fatalf("retry did not reject equivalent live path: %v", err)
	}
	assertFileContents(t, alias, "fixture")
	assertFileContents(t, target.path, "fixture")
	assertPurgePending(t, path, ids[:1])
}

func TestPurgeConfirmedTrashKeepsClaimedPreviewInSwappedAndOriginalCache(t *testing.T) {
	path, repo, ids := graphFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	cache := filepath.Join(path, ".loom", "thumbs")
	name := fmt.Sprintf("%d-640-0123456789abcdef.webp", target.id)
	preview := filepath.Join(cache, name)
	if err := os.WriteFile(preview, []byte("actual cached preview"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := commitConfirmedTrash(repo, []TrashPurgeTarget{target}); err != nil {
		t.Fatal(err)
	}
	oldCache := cache + ".original"
	if err := os.Rename(cache, oldCache); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(preview, []byte("unowned replacement cache file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "cache directory changed") {
		t.Fatalf("retry accepted a replaced cache: %v", err)
	}
	assertFileContents(t, preview, "unowned replacement cache file")
	assertFileContents(t, filepath.Join(oldCache, name), "actual cached preview")
	assertPurgePending(t, path, ids[:1])
	if err := os.Rename(cache, cache+".replacement"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(oldCache, cache); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(path, "live-asset-claims-preview.png")
	if err := os.Link(preview, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DB.Exec("INSERT INTO images(file_path) VALUES (?)", alias); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "current asset claims") {
		t.Fatalf("retry did not reject preview claimed by a current asset: %v", err)
	}
	assertFileContents(t, preview, "actual cached preview")
	assertFileContents(t, alias, "actual cached preview")
	assertPurgePending(t, path, ids[:1])
}

func TestPurgeConfirmedTrashNeverRemovesDirectoryAtTrackedFilePath(t *testing.T) {
	path, repo, ids := graphFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	held := target.path + ".original"
	replaceWithDirectory := func() {
		t.Helper()
		if err := os.Rename(target.path, held); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(target.path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	assertPreserved := func() {
		t.Helper()
		info, err := os.Lstat(target.path)
		if err != nil || !info.IsDir() {
			t.Fatalf("tracked path no longer holds the directory: %v, %v", info, err)
		}
		assertFileContents(t, held, "fixture")
	}
	replaceWithDirectory()
	if observed, err := observeTrashPurgeTarget(path, target.id, target.path, target.trashedAt); observed != nil || err == nil {
		t.Fatalf("confirmation authorized a directory: %v, %v", observed, err)
	}
	assertPreserved()
	if err := os.Remove(target.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(held, target.path); err != nil {
		t.Fatal(err)
	}
	if _, err := commitConfirmedTrash(repo, []TrashPurgeTarget{target}); err != nil {
		t.Fatal(err)
	}
	replaceWithDirectory()
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "not an eligible file") {
		t.Fatalf("retry accepted a directory: %v", err)
	}
	assertPreserved()
	assertPurgePending(t, path, ids[:1])
}

func TestPurgeTrashTokenNativeOnlyAndRevalidated(t *testing.T) {
	path, repo, ids := graphFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	listed, err := (&LibraryService{}).ListImages(path, LibraryQuery{Status: "trashed"})
	if err != nil || len(listed) != 1 || listed[0].PurgeTarget != nil {
		t.Fatalf("ordinary Trash query returned native Purge authorization: rows=%v err=%v", listed, err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	if target.trashedAt == "" {
		t.Fatal("native Trash snapshot omitted the timestamp")
	}
	if _, err := repo.DB.Exec("UPDATE images SET trashed_at=? WHERE id=?", "changed fixture token", target.id); err != nil {
		t.Fatal(err)
	}
	if committed, err := PurgeConfirmedTrash(path, []TrashPurgeTarget{target}); committed || !errors.Is(err, ErrTrashPurgeScopeChanged) {
		t.Fatalf("changed Trash timestamp: committed=%t err=%v", committed, err)
	}
	assertFileContents(t, target.path, "fixture")
}
