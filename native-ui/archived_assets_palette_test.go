package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeArchivedModeCommandPaletteSearchesAllNonTrashedAssets(t *testing.T) {
	fixture := seedArchivedAssetsFixture(t, "archived palette UI")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	if desktop.assetStatus != assetStatusArchived {
		t.Fatal("fixture did not enter Archived mode")
	}

	if err := tester.Click("Show commands"); err != nil {
		t.Fatalf("open command palette from workspace toolbar: %v", err)
	}
	if !desktop.palette.Open {
		t.Fatal("workspace toolbar did not open the command palette")
	}
	tester.Type("@")
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if !tester.Focused("Search repository assets") {
		t.Fatalf("@ mode did not focus repository asset search: %q", tester.Texts())
	}

	if desktop.paletteAssetSearch.total != 6 {
		t.Fatalf("palette repository asset count = %d, want 6 non-trashed rows", desktop.paletteAssetSearch.total)
	}
	for _, filename := range []string{"active-paired.png", "active-plain.png", "active-missing.png", "archived-paired.png", "archived-plain.png", "archived-missing.png"} {
		row := rowForName(desktop.workspace.Assets, filename)
		if row.ID == 0 {
			row = rowForName(desktop.workspace.ArchivedAssets, filename)
		}
		assertPaletteAssetListItem(t, tester, PaletteAsset{FileName: row.FileName, FilePath: row.FilePath}, true)
	}
	trashed := fixture.images["archived-trashed.png"]
	assertPaletteAssetListItem(t, tester, PaletteAsset{FileName: "archived-trashed.png", FilePath: trashed.FilePath}, false)

	chosen := rowForName(desktop.workspace.ArchivedAssets, "archived-plain.png")
	desktop.palette.Query = "@archived-plain.png"
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	clickPaletteAsset(t, tester, PaletteAsset{FileName: chosen.FileName, FilePath: chosen.FilePath})
	tester.Frame()
	row := rowForName(desktop.workspace.ArchivedAssets, chosen.FileName)
	if desktop.palette.Open || desktop.assetStatus != assetStatusArchived || desktop.page != assetsPage || desktop.selectedID != row.ID {
		t.Fatalf("archived palette activation left palette=%t status=%v page=%v selected=%d; want archived Assets row %q (%d)",
			desktop.palette.Open, desktop.assetStatus, desktop.page, desktop.selectedID, chosen.FileName, row.ID)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(row.ID, row.FileName)); !found {
		t.Fatalf("chosen archived asset is not visible after palette activation: %q", tester.Texts())
	}
	identity, _, _, _ := desktop.preview.current()
	if identity.imageID != row.ID {
		t.Fatalf("palette activation preview identity = %d, want active asset %d", identity.imageID, row.ID)
	}
}
