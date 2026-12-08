package service

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPurgeConfirmedTrashRefusesWindowsJunction(t *testing.T) {
	path, _, ids := graphFixture(t)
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
