package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeArchivedModeCommandPaletteShowsAndActivatesOnlyActiveAssets(t *testing.T) {
	fixture := seedArchivedAssetsFixture(t, "archived palette UI")
	desktop, _, tester := openArchivedAssetBrowser(t, fixture.path)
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
	if !tester.Focused("Browse active assets") {
		t.Fatalf("@ mode did not focus active asset browsing: %q", tester.Texts())
	}

	assets, _ := desktop.activePaletteAssets()
	if len(assets) != 3 {
		t.Fatalf("palette active asset count = %d, want 3: %#v", len(assets), assets)
	}
	chosen := assets[0]
	chosenLabel := chosen.FileName + ", " + chosen.FilePath
	if _, found := tester.AccessByRole(ui.RoleListItem, chosenLabel); !found {
		t.Fatalf("active palette option %q is missing: %q", chosenLabel, tester.Texts())
	}
	archived := rowForName(desktop.workspace.ArchivedAssets, "archived-plain.png")
	archivedLabel := archived.FileName + ", " + archived.FilePath
	if _, found := tester.AccessByRole(ui.RoleListItem, archivedLabel); found {
		t.Fatalf("Archived asset appeared as a command-palette option: %q", tester.Texts())
	}
	for _, result := range assets {
		if rowForName(desktop.workspace.ArchivedAssets, result.FileName).ID != 0 {
			t.Fatalf("active palette returned archived asset %q", result.FileName)
		}
	}

	clickPaletteAsset(t, tester, chosen)
	tester.Frame()
	row := rowForName(desktop.workspace.Assets, chosen.FileName)
	if desktop.palette.Open || desktop.assetStatus != assetStatusActive || desktop.page != assetsPage || desktop.selectedID != row.ID {
		t.Fatalf("active palette activation left palette=%t status=%v page=%v selected=%d; want active Assets row %q (%d)",
			desktop.palette.Open, desktop.assetStatus, desktop.page, desktop.selectedID, chosen.FileName, row.ID)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(row.ID, row.FileName)); !found {
		t.Fatalf("chosen active asset is not visible after palette activation: %q", tester.Texts())
	}
	identity, _, _, _ := desktop.preview.current()
	if identity.imageID != row.ID {
		t.Fatalf("palette activation preview identity = %d, want active asset %d", identity.imageID, row.ID)
	}
}
