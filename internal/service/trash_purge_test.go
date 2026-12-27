package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"loom/internal/store"
)

func TestPurgeConfirmedTrashRejectsWholeBatchAfterRestoreOrReplacement(t *testing.T) {
	for _, change := range []string{"restore", "replace"} {
		t.Run(change, func(t *testing.T) {
			path, repo, ids := purgeFixture(t)
			api := &ImageService{}
			if err := api.TrashImages(path, ids[:2]); err != nil {
				t.Fatal(err)
			}
			targets := purgeTargetsForTest(t, path, ids[:2])
			if change == "restore" {
				if err := api.RestoreImages(path, ids[1:2]); err != nil {
					t.Fatal(err)
				}
			} else {
				replaced := targets[1].path
				if err := os.Rename(replaced, replaced+".held"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(replaced, []byte("replacement"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if committed, err := PurgeConfirmedTrash(path, targets); committed || !errors.Is(err, ErrTrashPurgeScopeChanged) {
				t.Fatalf("stale confirmation: committed=%t err=%v", committed, err)
			}
			assertFileContents(t, targets[0].path, "fixture")
			if _, err := repo.GetImageByID(ids[0]); err != nil {
				t.Fatalf("valid peer was deleted by stale batch: %v", err)
			}
			if change == "restore" {
				assertFileContents(t, filepath.Join(path, "1.png"), "fixture")
			} else {
				assertFileContents(t, targets[1].path, "replacement")
				assertFileContents(t, targets[1].path+".held", "fixture")
			}
		})
	}
}

func TestPurgeConfirmedTrashRollsBackFilesOnDatabaseError(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:2]); err != nil {
		t.Fatal(err)
	}
	targets := purgeTargetsForTest(t, path, ids[:2])
	if _, err := repo.DB.Exec(fmt.Sprintf(`CREATE TRIGGER block_purge BEFORE DELETE ON images WHEN OLD.id=%d
		BEGIN SELECT RAISE(ABORT,'fixture blocks deletion'); END`, ids[1])); err != nil {
		t.Fatal(err)
	}
	if committed, err := PurgeConfirmedTrash(path, targets); committed || err == nil {
		t.Fatalf("failed write: committed=%t err=%v", committed, err)
	}
	for _, target := range targets {
		assertFileContents(t, target.path, "fixture")
		if _, err := repo.GetImageByID(target.id); err != nil {
			t.Fatalf("failed purge removed row %d: %v", target.id, err)
		}
	}
	if pending, err := PendingTrashCleanup(t.Context(), path); err != nil || len(pending) != 0 {
		t.Fatalf("failed transaction created pending cleanup: %v, %v", pending, err)
	}
}

func TestPurgeConfirmedTrashRetryRetainsReplacementThenRemovesReturnedOriginal(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	if _, err := commitConfirmedTrash(repo, []TrashPurgeTarget{target}); err != nil {
		t.Fatal(err)
	}
	// Simulate a prior process stopping after the durable commit. A new
	// entry at this name is not authorized by the old record.
	held := target.path + ".held"
	if err := os.Rename(target.path, held); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.path, []byte("external replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil {
		t.Fatal("retry treated a replacement as owned bytes")
	}
	assertFileContents(t, target.path, "external replacement")
	assertFileContents(t, held, "fixture")
	assertPurgePending(t, path, ids[:1])
	if err := os.Rename(target.path, target.path+".replacement"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(held, target.path); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	assertFileContents(t, target.path+".replacement", "external replacement")
	if _, err := os.Lstat(target.path); !os.IsNotExist(err) {
		t.Fatalf("explicit retry left the returned original: %v", err)
	}
	assertPurgePending(t, path, nil)
}

func assertPurgePending(t *testing.T, path string, ids []int64) {
	t.Helper()
	if pending, err := PendingTrashCleanup(t.Context(), path); err != nil || !slices.Equal(pending, ids) {
		t.Fatalf("pending cleanup = %v, %v; want %v", pending, err, ids)
	}
}

// Register media with the same canonical path used by normal discovery.
// On Windows t.TempDir can contain an 8.3 spelling of a parent directory.
func purgeFixture(t *testing.T) (string, *store.Repo, []int64) {
	t.Helper()
	repo, err := store.Bootstrap(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	for i := range 4 {
		path := filepath.Join(repo.Path, fmt.Sprintf("%d.png", i))
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if count, err := repo.RegisterImages(t.Context()); err != nil || count != 4 {
		t.Fatalf("register disposable purge media: count=%d err=%v", count, err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 4 {
		t.Fatalf("read disposable purge catalog: rows=%d err=%v", len(images), err)
	}
	slices.SortFunc(images, func(a, b store.Image) int { return strings.Compare(a.FilePath, b.FilePath) })
	ids := make([]int64, len(images))
	for i, image := range images {
		ids[i] = image.ID
	}
	return repo.Path, repo, ids
}

func purgeTargetsForTest(t *testing.T, path string, ids []int64) []TrashPurgeTarget {
	t.Helper()
	rows, err := ListImagesContext(t.Context(), path, LibraryQuery{Status: "trashed", IncludeTrashPurgeTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	var targets []TrashPurgeTarget
	for _, id := range ids {
		var found bool
		for _, row := range rows {
			if row.ID != id {
				continue
			}
			found = true
			if row.PurgeTarget == nil || row.PurgeTarget.entryIdentity == "" {
				_, reason := observeTrashPurgeTarget(repo.Path, id, row.FilePath, "")
				t.Fatalf("purge fixture %d lacks a verified file at %q (canonical root %q, missing=%v): %v",
					id, row.FilePath, repo.Path, row.Missing, reason)
			}
			targets = append(targets, *row.PurgeTarget)
			break
		}
		if !found {
			t.Fatalf("purge fixture %d is absent from the Trash catalog", id)
		}
	}
	return targets
}

func TestPurgeConfirmedTrashKeepsSiblingPreviewAndUnownedReplacementStash(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "[ab]")
	// Normal repository selection points to an existing directory.
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := store.Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	path := repo.Path
	source := filepath.Join(path, "target.png")
	if err := os.WriteFile(source, []byte("target source"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RegisterImages(t.Context()); err != nil {
		t.Fatal(err)
	}
	images, err := repo.ListImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("fixture catalog = %+v, %v", images, err)
	}
	id := images[0].ID
	cacheName := fmt.Sprintf("%d-640-0123456789abcdef.webp", id)
	ownPreview := filepath.Join(path, ".loom", "thumbs", cacheName)
	systemPreview := filepath.Join(systemBudgetTestCache(t, path), "thumbs", cacheName)
	systemOtherID := filepath.Join(filepath.Dir(systemPreview), fmt.Sprintf("%d0-640-0123456789abcdef.webp", id))
	malformedPreview := filepath.Join(path, ".loom", "thumbs", fmt.Sprintf("%d-640-not-generated.webp", id))
	wrongTierPreview := filepath.Join(path, ".loom", "thumbs", fmt.Sprintf("%d-641-0123456789abcdef.webp", id))
	otherIDPreview := filepath.Join(path, ".loom", "thumbs", fmt.Sprintf("%d0-640-0123456789abcdef.webp", id))
	siblingPreview := filepath.Join(parent, "a", ".loom", "thumbs", cacheName)
	stash := filepath.Join(path, ".loom", "trash", "replacements", fmt.Sprint(id), "nested", "unowned.bin")
	for file, contents := range map[string]string{
		ownPreview: "own preview", otherIDPreview: "other ID", siblingPreview: "sibling preview", stash: "unowned stash byte",
		malformedPreview: "malformed name", wrongTierPreview: "unsupported tier",
		systemPreview: "system preview", systemOtherID: "system other ID",
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&ImageService{}).TrashImages(path, []int64{id}); err != nil {
		t.Fatal(err)
	}
	targets := purgeTargetsForTest(t, path, []int64{id})
	if committed, err := PurgeConfirmedTrash(path, targets); !committed || err != nil {
		t.Fatalf("permanent delete: committed=%t err=%v", committed, err)
	}
	for _, preview := range []string{ownPreview, systemPreview} {
		if _, err := os.Lstat(preview); !os.IsNotExist(err) {
			t.Fatalf("cleanup did not remove the selected repo's exact preview %q: %v", preview, err)
		}
	}
	assertFileContents(t, systemOtherID, "system other ID")
	assertFileContents(t, malformedPreview, "malformed name")
	assertFileContents(t, wrongTierPreview, "unsupported tier")
	assertFileContents(t, otherIDPreview, "other ID")
	assertFileContents(t, siblingPreview, "sibling preview")
	assertFileContents(t, stash, "unowned stash byte")
}

func TestPurgeConfirmedTrashRetryRefusesCurrentCatalogClaim(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	targets := purgeTargetsForTest(t, path, ids[:1])
	if _, err := commitConfirmedTrash(repo, targets); err != nil {
		t.Fatal(err)
	}
	claimedPath := targets[0].path
	result, err := repo.DB.Exec("INSERT INTO images(file_path) VALUES (?)", claimedPath)
	if err != nil {
		t.Fatal(err)
	}
	claimID, err := result.LastInsertId()
	if err != nil || claimID == ids[0] {
		t.Fatalf("new live claim identity: id=%d err=%v", claimID, err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "current asset claims") {
		t.Fatalf("retry did not reject the live source claim: %v", err)
	}
	assertFileContents(t, claimedPath, "fixture")
	if row, err := repo.GetImageByID(claimID); err != nil || row.FilePath != claimedPath || row.Trashed {
		t.Fatalf("retry affected new live row: row=%+v err=%v", row, err)
	}
	assertPurgePending(t, path, ids[:1])
}

func TestPurgeConfirmedTrashRetryRejectsSwappedParentWithSameFile(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	if _, err := commitConfirmedTrash(repo, []TrashPurgeTarget{target}); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(target.path)
	heldParent := parent + ".held"
	if err := os.Rename(parent, heldParent); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "Trash parent changed") {
		t.Fatalf("retry accepted replaced empty parent: %v", err)
	}
	assertPurgePending(t, path, ids[:1])
	original := filepath.Join(heldParent, filepath.Base(target.path))
	if err := os.Rename(original, target.path); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err == nil || !strings.Contains(err.Error(), "Trash parent changed") {
		t.Fatalf("retry accepted replaced parent with the authorized file: %v", err)
	}
	assertFileContents(t, target.path, "fixture")
	if err := os.Rename(target.path, original); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(heldParent, parent); err != nil {
		t.Fatal(err)
	}
	if err := RetryConfirmedTrashCleanup(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	assertPurgePending(t, path, nil)
}

func TestPurgeConfirmedTrashRejectsLinkedParentsAndKeepsLinkTarget(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	// Link only inside the disposable repository; Windows test runners
	// can lack symbolic-link privilege. Swapped real dirs are tested above.
	probe := filepath.Join(path, "link-fixture")
	if err := os.Symlink(path, probe); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic-link privilege unavailable: %v", err)
		}
		t.Fatal(err)
	}
	defer os.Remove(probe)
	parent := filepath.Dir(target.path)
	heldParent := parent + ".held"
	if err := os.Rename(parent, heldParent); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(heldParent, parent); err != nil {
		t.Fatal(err)
	}
	if committed, err := PurgeConfirmedTrash(path, []TrashPurgeTarget{target}); committed || !errors.Is(err, ErrTrashPurgeScopeChanged) {
		t.Fatalf("linked source parent: committed=%t err=%v", committed, err)
	}
	assertFileContents(t, target.path, "fixture")
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(heldParent, parent); err != nil {
		t.Fatal(err)
	}

	private := filepath.Join(path, ".loom", "import-anchors", "fixture")
	redirect := filepath.Join(path, ".loom", "unowned-anchor")
	for _, dir := range []string{private, redirect} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	anchorPath := filepath.Join(private, "original")
	otherPath := filepath.Join(redirect, "original")
	if err := os.WriteFile(otherPath, []byte("retained bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := hashImportFile(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	anchor := purgeAnchor{path: anchorPath, identity: store.FileIdentityAt(otherPath, info), hash: hash}
	if err := os.Remove(private); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(redirect, private); err != nil {
		t.Fatal(err)
	}
	if err := removeConfirmedPurgeAnchor(repo, anchor, ""); err == nil {
		t.Fatal("anchor unlink accepted a linked private parent")
	}
	assertFileContents(t, otherPath, "retained bytes")

	// A final symlink in genuine Trash is a different case. Unix can
	// prove its inode and remove the link itself; Windows must refuse.
	original := target.path + ".original"
	if err := os.Rename(target.path, original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, target.path); err != nil {
		t.Fatal(err)
	}
	observed, err := observeTrashPurgeTarget(path, target.id, target.path, target.trashedAt)
	if runtime.GOOS == "windows" {
		if observed != nil || err == nil || !strings.Contains(err.Error(), "review it manually") {
			t.Fatalf("Windows accepted unverified link: target=%+v err=%v", observed, err)
		}
		if _, err := os.Readlink(target.path); err != nil {
			t.Fatal(err)
		}
	} else {
		if err != nil {
			t.Fatal(err)
		}
		if committed, err := PurgeConfirmedTrash(path, []TrashPurgeTarget{*observed}); !committed || err != nil {
			t.Fatalf("Unix link purge: committed=%t err=%v", committed, err)
		}
		if _, err := os.Lstat(target.path); !os.IsNotExist(err) {
			t.Fatalf("Unix purge left authorized link: %v", err)
		}
	}
	assertFileContents(t, original, "fixture")
}

func TestPurgeConfirmedTrashRemovesOwnedImportAnchorOnly(t *testing.T) {
	repo, sources := makeImportModeFixture(t, t.TempDir(), "linked.png", "copied.png")
	linked, anchor := createHardlinkForLifecycleTest(t, repo, sources[0])
	copied, err := importNativePaths(repo, sources[1:], importCopy, false, 0, 0)
	if err != nil || len(copied) != 1 {
		t.Fatalf("import copy: ids=%v err=%v", copied, err)
	}
	ids := append(slices.Clone(linked), copied...)
	if err := (&ImageService{}).TrashImages(repo, ids); err != nil {
		t.Fatal(err)
	}
	targets := purgeTargetsForTest(t, repo, ids)
	other := filepath.Join(filepath.Dir(anchor), "unowned")
	if err := os.WriteFile(other, []byte("unowned anchor peer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if committed, err := PurgeConfirmedTrash(repo, targets); !committed || err != nil {
		t.Fatalf("owned import purge: committed=%t err=%v", committed, err)
	}
	for _, target := range targets {
		expectAbsentImport(t, target.path)
	}
	expectAbsentImport(t, anchor)
	expectImportBytes(t, sources[0], "linked.png")
	expectImportBytes(t, sources[1], "copied.png")
	assertFileContents(t, other, "unowned anchor peer")
	assertPurgePending(t, repo, nil)
}
