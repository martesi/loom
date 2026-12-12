package nativeui

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeArchivedAssetShowsCachedPreviewInAssetsPane(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	repositoryPath, asset := seedArchivedCachedPreviewAsset(t, "archived cached preview")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, repositoryPath)
	openCatalogFilters(t, tester)
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	row := rowForName(desktop.workspace.ArchivedAssets, "fixture.png")
	if row.ID != asset.ID {
		t.Fatalf("archived fixture row ID = %d, want %d", row.ID, asset.ID)
	}
	label := assetListItemLabel(row.ID, row.FileName)
	clickDrawerPaletteControl(t, tester, label)
	awaitCatalogPoster(t, desktop, dispatcher, tester, assetPosterKey(row))
	button, ok := tester.AccessByRole(ui.RoleButton, label)
	if !ok || !button.Checked || desktop.selectedID != 0 ||
		!canvasPosterHasFixturePixels(tester.Image(), button.Bounds) {
		t.Fatal("Archived drawer did not select and show its real cached poster")
	}
}

func TestNativeArchivedAssetReloadClearsSelectionAfterUnarchive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	repositoryPath, asset := seedArchivedCachedPreviewAsset(t, "archived reload preview")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, repositoryPath)
	openCatalogFilters(t, tester)
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	row := rowForName(desktop.workspace.ArchivedAssets, "fixture.png")
	clickDrawerPaletteControl(t, tester, assetListItemLabel(row.ID, row.FileName))
	key := assetPosterKey(row)
	awaitCatalogPoster(t, desktop, dispatcher, tester, key)

	if err := (&service.ImageService{}).SetArchived(repositoryPath, asset.ID, false); err != nil {
		t.Fatalf("unarchive selected asset through ImageService: %v", err)
	}
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()

	if desktop.assetStatus != assetStatusArchived || desktop.selectedID != 0 ||
		len(desktop.canvasDrawers.assetsSelection) != 0 || desktop.canvasPosterBitmaps[key] != nil {
		t.Fatal("same-repository reload retained the removed Archived selection or poster")
	}
	if len(desktop.workspace.ArchivedAssets) != 0 || rowForName(desktop.workspace.Assets, "fixture.png").ID != asset.ID {
		t.Fatalf("reloaded snapshots did not reflect the unarchive: active=%#v archived=%#v",
			desktop.workspace.Assets, desktop.workspace.ArchivedAssets)
	}
	if _, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(row.ID, row.FileName)); found {
		t.Fatal("reload left the stale archived row and poster mounted")
	}
}

func seedArchivedCachedPreviewAsset(t *testing.T, name string) (string, store.Image) {
	t.Helper()
	repositoryPath, asset, _ := seedCachedPreviewRepository(t, name)
	if err := (&service.ImageService{}).SetArchived(repositoryPath, asset.ID, true); err != nil {
		t.Fatalf("archive cached-preview fixture: %v", err)
	}
	seedPreviewCache(t, repositoryPath, asset, canvasPosterTier)
	return repositoryPath, asset
}
