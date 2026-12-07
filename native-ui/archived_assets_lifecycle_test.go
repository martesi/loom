package nativeui

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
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
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(workspace.Assets)
	desktop.assetTagFilterCatalog = desktop.tagFilterCatalog
	t.Cleanup(func() { closeDesktopAndWait(t, desktop) })
	desktop.assetStatusAction()(assetStatusArchived)
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Frame()
	if !tester.HasText("0 shown of 0 archived") || !tester.HasText("No archived assets in this repository.") {
		t.Fatalf("empty Archived state is missing: %q", tester.Texts())
	}
}
