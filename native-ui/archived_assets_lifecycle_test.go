package nativeui

import (
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/service"
)

func TestNativeAssetStatusResetsOnRepositoryChangeBackAndClose(t *testing.T) {
	isolateConfigDir(t)
	firstFixture := seedArchivedAssetsFixture(t, "first status lifecycle")
	secondFixture := seedArchivedAssetsFixture(t, "second status lifecycle")
	firstWorkspace, err := LoadWorkspace(repoapp.Repository{Path: firstFixture.path, Name: "first status lifecycle"})
	if err != nil {
		t.Fatal(err)
	}
	secondWorkspace, err := LoadWorkspace(repoapp.Repository{Path: secondFixture.path, Name: "second status lifecycle"})
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	desktop.workspace = firstWorkspace
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(firstWorkspace.Assets)
	desktop.assetTagFilterCatalog = desktop.tagFilterCatalog
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.runOnUI(func() { desktop.setAssetStatusOnUI(assetStatusArchived) })
	if desktop.assetStatus != assetStatusArchived {
		t.Fatal("fixture did not enter Archived mode")
	}

	previousVersion := desktop.assetStatusVersion
	desktop.runOnUI(func() {
		desktop.finishNavigationResultOnUI(&desktopNavigationResult{
			generation: desktop.generation,
			payload:    desktopNavigationPayload{workspace: secondWorkspace},
		})
	})
	if desktop.workspace.Repository.Path != secondFixture.path || desktop.assetStatus != assetStatusActive ||
		desktop.assetStatusVersion <= previousVersion {
		t.Fatalf("repository change retained status: path=%q status=%v version=%d previous=%d",
			desktop.workspace.Repository.Path, desktop.assetStatus, desktop.assetStatusVersion, previousVersion)
	}

	setStatus := desktop.assetStatusAction()
	setStatus(assetStatusArchived)
	desktop.runOnUI(desktop.clearWorkspaceForRecent)
	if desktop.workspace != nil || desktop.assetStatus != assetStatusActive {
		t.Fatalf("Back retained Archived mode: workspace=%#v status=%v", desktop.workspace, desktop.assetStatus)
	}

	desktop.runOnUI(func() {
		desktop.workspace = secondWorkspace
		desktop.tagFilterCatalog = buildAssetTagFilterCatalog(secondWorkspace.Assets)
		desktop.assetTagFilterCatalog = desktop.tagFilterCatalog
		desktop.setAssetStatusOnUI(assetStatusArchived)
	})
	desktop.Close()
	if desktop.assetStatus != assetStatusActive {
		t.Fatalf("Close retained Archived mode: %v", desktop.assetStatus)
	}
	if filepath.Clean(desktop.workspace.Repository.Path) != filepath.Clean(secondFixture.path) {
		t.Fatal("Close unexpectedly replaced the retained workspace")
	}
}

func TestNativeAssetsArchiveEmptyState(t *testing.T) {
	isolateConfigDir(t)
	repository := seedRepositoryWithOneImage(t, filepath.Join(t.TempDir(), "active only"))
	workspace, err := LoadWorkspace(repository)
	if err != nil {
		t.Fatal(err)
	}
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	desktop.workspace = workspace
	desktop.page = canvasPage
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(workspace.Assets)
	desktop.assetTagFilterCatalog = desktop.tagFilterCatalog
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.assetStatusAction()(assetStatusArchived)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Frame()
	openCatalogDrawer(t, tester)
	if !tester.HasText("0 assets") || !tester.HasText("No archived assets in this repository.") {
		t.Fatalf("empty Archived state is missing: %q", tester.Texts())
	}
}

func openArchivedAssetBrowser(t *testing.T, repositoryPath string) (*Desktop, *queuedDispatcher, *ui.Tester) {
	t.Helper()
	desktop := NewDesktop(nil)
	dispatcher := newQueuedDispatcher()
	desktop.attachDispatcher(dispatcher)
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	tester := ui.NewTester(desktop.View, float32(1200), float32(800))
	desktop.openRepository(repositoryPath)
	awaitRepositoryPhase(t, dispatcher, func() bool { return desktop.loading }, nil, "repository startup")
	tester.Frame()
	return desktop, dispatcher, tester
}

func TestNativeSameRepositoryReloadClearsSelectionRemovedFromCanvas(t *testing.T) {
	isolateConfigDir(t)
	desktop := NewDesktop(nil)
	desktop.attachDispatcher(newQueuedDispatcher())
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.workspace = &WorkspaceData{
		Repository: repoapp.Repository{Path: "/same-repository"},
		Canvas:     &service.CanvasData{Images: []service.ImageInfo{{ID: 41}}},
	}
	desktop.page = canvasPage
	desktop.selectedID = 41
	desktop.previewStatus = previewViewState{Kind: previewViewReady}
	desktop.ensurePreviewBitmap()
	desktop.previewPixels.Set(0, 0, color.RGBA{R: 255, A: 255})
	desktop.preview.setRepository("/same-repository")()
	desktop.preview.setSelectionForSnapshot(41, false, false, desktop.assetStatusVersion)()

	desktop.runOnUI(func() {
		desktop.finishNavigationOnUI(&desktopNavigationResult{
			generation: desktop.generation,
			payload: desktopNavigationPayload{workspace: &WorkspaceData{
				Repository: repoapp.Repository{Path: "/same-repository"},
				Canvas:     &service.CanvasData{},
			}},
		})
	})
	identity, _, requested, _ := desktop.preview.current()
	if desktop.selectedID != 0 || desktop.previewStatus.Kind != previewViewIdle || identity.imageID != 0 || requested ||
		desktop.previewPixels.RGBAAt(0, 0).A != 0 {
		t.Fatalf("Canvas reload retained a removed selection/preview: selected=%d status=%+v identity=%+v requested=%t pixel=%v",
			desktop.selectedID, desktop.previewStatus, identity, requested, desktop.previewPixels.RGBAAt(0, 0))
	}
}
