package nativeui

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeDrawerMissingRespectsStatusWithoutFileActions(t *testing.T) {
	fixture := seedArchivedAssetsFixture(t, "explicit missing status")
	d, _, tester := openArchivedAssetBrowser(t, fixture.path)
	chooseFloatingFilterChip(t, tester, "Source availability", "No source")
	assertVisibleAssetNames(t, tester, fixture, "active-missing.png")
	chooseFloatingFilterChip(t, tester, "Asset Status", "Archived")
	if d.assetStatus != assetStatusArchived || d.availabilityFilter != availabilityMissingActive {
		t.Fatal("Archived lost the existing No source filter")
	}
	assertVisibleAssetNames(t, tester, fixture, "archived-missing.png")
	id := fixture.images["archived-missing.png"].ID
	label := assetListItemLabel(id, "archived-missing.png")
	clickDrawerPaletteControl(t, tester, label)
	if !slices.Equal(d.canvasDrawers.assetsSelection, []int64{id}) || d.selectedID != 0 {
		t.Fatal("Missing selection changed its exact target or the Canvas")
	}
	if err := tester.RightClick(label); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, action := range []string{"Copy", "Show in Folders", "Compress…", "Rename…", "Trash selected Assets", "Restore from trash", "Permanently purge selected assets"} {
		if _, found := tester.AccessByRole(ui.RoleMenuItem, action); found {
			t.Fatalf("missing drawer asset offered file action %q", action)
		}
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.Key(0, ui.KeyDelete)
	tester.Frame()
	if d.trashConfirmation != nil || d.assetLifecycleCommandID != 0 {
		t.Fatal("Delete attempted a missing file mutation")
	}
	chooseFloatingFilterChip(t, tester, "Asset Status", "Active")
	if len(d.canvasDrawers.assetsSelection) != 0 {
		t.Fatal("changing scope retained the hidden archived selection")
	}
	assertVisibleAssetNames(t, tester, fixture, "active-missing.png")
	chooseFloatingFilterChip(t, tester, "Source availability", "All")
	assertVisibleAssetNames(t, tester, fixture, "active-plain.png", "active-missing.png", "active-paired.png")
}
