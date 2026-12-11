package nativeui

import (
	"testing"
)

func TestNativeArchivedModeCommandPaletteSearchesAllNonTrashedAssets(t *testing.T) {
	fixture := seedArchivedAssetsFixture(t, "archived palette UI")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, fixture.path)
	openCatalogFilters(t, tester)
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

	chosen := rowForName(desktop.workspace.ArchivedAssets, "archived-missing.png")
	desktop.palette.Query = "@archived-missing.png"
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	clickPaletteAsset(t, tester, PaletteAsset{FileName: chosen.FileName, FilePath: chosen.FilePath})
	tester.Frame()
	row := rowForName(desktop.workspace.ArchivedAssets, chosen.FileName)
	if desktop.assetStatus != assetStatusArchived {
		t.Fatal("archived palette activation left the Archived shelf")
	}
	assertPaletteRevealedDrawerAsset(t, desktop, tester, row.ID, row.FileName)
}
