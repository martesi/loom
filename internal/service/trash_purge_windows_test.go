package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPurgeConfirmedTrashRefusesWindowsJunction(t *testing.T) {
	path, _, ids := purgeFixture(t)
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	target := purgeTargetsForTest(t, path, ids[:1])[0]
	parent := filepath.Dir(target.path)
	held := parent + ".held"
	if err := os.Rename(parent, held); err != nil {
		t.Fatal(err)
	}
	// Directory junctions do not require symbolic-link privilege.
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", parent, held).CombinedOutput(); err != nil {
		t.Fatalf("create disposable directory junction: %v, %s", err, out)
	}
	if committed, err := PurgeConfirmedTrash(path, []TrashPurgeTarget{target}); committed || !errors.Is(err, ErrTrashPurgeScopeChanged) {
		t.Fatalf("junction redirected Trash: committed=%t err=%v", committed, err)
	}
	assertFileContents(t, target.path, "fixture")
}

// A physically equivalent Windows alias can appear in older catalog rows.
// Existing Trash may set only the row flag; strict Purge must not authorize
// bytes that remain outside its verified Trash directory.
func TestPurgeConfirmedTrashRefusesLegacyAliasWithoutVerifiedMove(t *testing.T) {
	path, repo, ids := purgeFixture(t)
	original, err := repo.GetImageByID(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "other-spelling")
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", alias, path).CombinedOutput(); err != nil {
		t.Fatalf("create disposable repository junction: %v, %s", err, out)
	}
	aliasedFile := filepath.Join(alias, filepath.Base(original.FilePath))
	assertFileContents(t, aliasedFile, "fixture")
	if _, err := repo.DB.Exec("UPDATE images SET file_path=? WHERE id=?", aliasedFile, original.ID); err != nil {
		t.Fatal(err)
	}
	if err := (&ImageService{}).TrashImages(path, ids[:1]); err != nil {
		t.Fatal(err)
	}
	rows, err := ListImagesContext(t.Context(), path, LibraryQuery{Status: "trashed", IncludeTrashPurgeTargets: true})
	if err != nil || len(rows) != 1 || rows[0].FilePath != aliasedFile || rows[0].PurgeTarget != nil {
		t.Fatalf("flag-only legacy Trash is not eligible for native Purge: rows=%+v error=%v", rows, err)
	}
	assertFileContents(t, original.FilePath, "fixture")
	assertFileContents(t, aliasedFile, "fixture")
}
