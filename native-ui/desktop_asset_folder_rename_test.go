package nativeui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeFolderRowRenameKeepsSelectionAndRejectsPathNames(t *testing.T) {
	fixture, parent := seedAssetFolderRevealFixture(t)
	d, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	openCatalogDrawer(t, tester)
	tester.Resize(float32(1250), float32(1000))
	tester.Frame()
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; texts=%q", label, err, tester.Texts())
		}
		tester.Frame()
	}
	id := fixture.ids["a.png"]
	unrelated := fixture.ids["b.png"]
	label := assetListItemLabel(id, "a.png")
	click(assetListItemLabel(unrelated, "b.png"))
	if err := tester.RightClick(label); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleMenuItem, "Rename…"); ok {
		t.Fatal("All Assets offered the Folders-only Rename action")
	}
	click("Show in Folders")
	awaitAssetFolderRevealFixture(t, d, dispatcher, tester)
	tester.Frame()
	if d.assetFolder == nil || d.assetFolder.path != parent || !tester.Focused(label) {
		t.Fatal("target row is not focused in its physical folder")
	}
	openRename := func() {
		t.Helper()
		if err := tester.RightClick(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		click("Rename…")
		if field, ok := tester.AccessByRole(ui.RoleTextField, "Rename file"); !ok || !field.Focused {
			t.Fatalf("Rename did not focus the file-name field: %+v found=%t", field, ok)
		}
	}
	openRename()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if d.assetFolderRename != nil || !tester.Focused(label) {
		t.Fatalf("canceling Rename: open=%t focused=%t texts=%q", d.assetFolderRename != nil, tester.Focused(label), tester.Texts())
	}
	openRename()
	typeNameAndWait := func(name string) {
		t.Helper()
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(name)
		tester.Frame()
		tester.Key(0, ui.KeyEnter)
		tester.Frame()
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolderRename != nil && d.assetFolderRename.running }, nil, "folder row rename")
		tester.Frame()
	}
	typeNameAndWait("../escape.png")
	if d.assetFolderRename == nil || !tester.HasText("Enter a valid media file name without a folder path.") {
		t.Fatalf("Rename accepted a path: %q", tester.Texts())
	}
	old := filepath.Join(fixture.path, parent, "a.png")
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("invalid rename touched the original: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.path, filepath.Dir(parent), "escape.png")); !os.IsNotExist(err) {
		t.Fatalf("invalid rename escaped its folder: %v", err)
	}
	typeNameAndWait("renamed.png")
	want := filepath.Join(fixture.path, parent, "renamed.png")
	renamed, err := (&service.ImageService{}).GetImage(fixture.path, id)
	if err != nil || renamed == nil || renamed.ID != id || renamed.FilePath != want {
		t.Fatalf("rename did not keep the identity and folder: %+v, %v", renamed, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old name still exists after rename: %v", err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	if d.assetFolderRename != nil || !tester.Focused(assetListItemLabel(id, "renamed.png")) ||
		!slices.Equal(d.canvasDrawers.assetsSelection, []int64{unrelated}) || d.canvasDrawers.assetsAnchor != unrelated {
		t.Fatalf("rename changed the active selection or did not restore row focus: selected=%d anchor=%d", d.selectedID, d.assetSelectionAnchor)
	}
}
