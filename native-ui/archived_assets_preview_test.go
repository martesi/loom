package nativeui

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"

	"loom/internal/service"
	"loom/internal/store"
)

func TestNativeArchivedAssetShowsCachedPreviewInAssetsPane(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	repositoryPath, asset := seedArchivedCachedPreviewAsset(t, "archived cached preview")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, repositoryPath)
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	row := rowForName(desktop.workspace.ArchivedAssets, "fixture.png")
	if row.ID != asset.ID {
		t.Fatalf("archived fixture row ID = %d, want %d", row.ID, asset.ID)
	}
	clickAssetListItem(t, tester, desktop, row.ID, row.FileName)
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)

	identity, _, requested, _ := desktop.preview.current()
	if desktop.selectedID != asset.ID || identity.imageID != asset.ID || identity.assetStatusVersion != desktop.assetStatusVersion || requested {
		t.Fatalf("Archived preview selection = id:%d identity:%+v requested:%t", desktop.selectedID, identity, requested)
	}
	if !hasExpectedPreviewBitmap(desktop.previewPixels) || !hasExpectedPreviewPixels(tester.Image(), desktop.previewPixels) {
		writeScreenshot(t, "archived-assets-cached-preview-missing-pixels", tester.Image())
		t.Fatal("Archived Assets pane did not render the real cached WebP preview")
	}
}

func TestNativeArchivedAssetReloadClearsSelectionAfterUnarchive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real cached preview session is supported on Linux only")
	}
	repositoryPath, asset := seedArchivedCachedPreviewAsset(t, "archived reload preview")
	desktop, dispatcher, tester := openArchivedAssetBrowser(t, repositoryPath)
	var previewCalls atomic.Int32
	originalLookup := desktop.preview.lookup
	desktop.preview.lookup = func(ctx context.Context, session desktopPreviewSession, request service.PreviewRequest) (service.PreviewResult, error) {
		previewCalls.Add(1)
		return originalLookup(ctx, session, request)
	}
	chooseAssetStatusWithKeyboard(t, tester, assetStatusArchived)
	row := rowForName(desktop.workspace.ArchivedAssets, "fixture.png")
	clickAssetListItem(t, tester, desktop, row.ID, row.FileName)
	waitDesktopPreview(t, desktop, dispatcher, tester, previewViewReady)
	if previewCalls.Load() != 1 {
		t.Fatalf("initial Archived preview lookup count = %d, want one", previewCalls.Load())
	}

	if err := (&service.ImageService{}).SetArchived(repositoryPath, asset.ID, false); err != nil {
		t.Fatalf("unarchive selected asset through ImageService: %v", err)
	}
	desktop.openRepository(repositoryPath)
	awaitDesktopLoad(t, desktop, dispatcher)
	tester.Frame()

	if desktop.assetStatus != assetStatusArchived || desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle {
		t.Fatalf("same-repository reload retained selection/preview: status=%v selected=%d preview=%+v",
			desktop.assetStatus, desktop.selectedID, desktop.previewStatus)
	}
	identity, _, requested, _ := desktop.preview.current()
	if identity.imageID != 0 || requested || previewCalls.Load() != 1 {
		t.Fatalf("reload scheduled a preview for the removed Archived row: identity=%+v requested=%t calls=%d",
			identity, requested, previewCalls.Load())
	}
	if len(desktop.workspace.ArchivedAssets) != 0 || rowForName(desktop.workspace.Assets, "fixture.png").ID != asset.ID {
		t.Fatalf("reloaded snapshots did not reflect the unarchive: active=%#v archived=%#v",
			desktop.workspace.Assets, desktop.workspace.ArchivedAssets)
	}
	if desktop.previewPixels == nil || desktop.previewPixels.RGBAAt(48, 144).A != 0 {
		t.Fatal("reload left the old Archived preview pixels in the pane")
	}
}

func seedArchivedCachedPreviewAsset(t *testing.T, name string) (string, store.Image) {
	t.Helper()
	repositoryPath, asset, _ := seedCachedPreviewRepository(t, name)
	if err := (&service.ImageService{}).SetArchived(repositoryPath, asset.ID, true); err != nil {
		t.Fatalf("archive cached-preview fixture: %v", err)
	}
	return repositoryPath, asset
}
