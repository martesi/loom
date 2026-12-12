package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func assertPaletteRevealedDrawerAsset(t *testing.T, desktop *Desktop, tester *ui.Tester, id int64, name string) {
	t.Helper()
	if desktop.palette.Open || desktop.page != canvasPage || !desktop.canvasDrawers.assetsVisible ||
		!slices.Equal(desktop.canvasDrawers.assetsSelection, []int64{id}) {
		t.Fatalf("unplaced hit %s: palette=%t page=%d shelf=%t selection=%v Canvas selection=%d, want only %d in the Canvas Assets shelf",
			name, desktop.palette.Open, desktop.page, desktop.canvasDrawers.assetsVisible, desktop.canvasDrawers.assetsSelection, desktop.selectedID, id)
	}
	option, found := tester.AccessByRole(ui.RoleButton, assetListItemLabel(id, name))
	if !found || !option.Checked || option.Offscreen {
		t.Fatalf("revealed asset is not visible and selected: %+v found=%t", option, found)
	}
}

func TestDesktopCommandPaletteSearchesRepositoryAssets(t *testing.T) {
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), "active assets palette")
	if err := os.MkdirAll(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	for index, name := range []string{"active-first.png", "active-second.png", "archived.png", "trashed.png"} {
		writePNG(t, filepath.Join(repositoryPath, name), color.RGBA{R: uint8(40 + index*30), A: 255})
	}

	repository, err := store.Bootstrap(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ScanAndRegisterImages(context.Background()); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	images, err := repository.ListImages()
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	var archivedID, trashedID int64
	var archivedPath, trashedPath string
	for _, image := range images {
		switch filepath.Base(image.FilePath) {
		case "archived.png":
			archivedID, archivedPath = image.ID, image.FilePath
		case "trashed.png":
			trashedID, trashedPath = image.ID, image.FilePath
		}
	}
	if archivedID == 0 || trashedID == 0 {
		_ = repository.Close()
		t.Fatalf("fixture status ids: archived=%d trashed=%d", archivedID, trashedID)
	}
	if err := repository.SetArchived(archivedID, true); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.SetTrashed(trashedID, true); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repositoryPath, "active-second.png")); err != nil {
		t.Fatal(err)
	}

	workspace, err := LoadWorkspace(repoapp.Repository{Path: repositoryPath, Name: "Active assets palette"})
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Assets) != 2 {
		t.Fatalf("loaded active asset count = %d, want 2: %#v", len(workspace.Assets), workspace.Assets)
	}
	wantID := mustPaletteAssetID(t, workspace, "active-first.png")
	wantName := "active-first.png"
	wantAsset := paletteAssetFromWorkspace(t, workspace, wantName)
	desktop := &Desktop{
		workspace:        workspace,
		page:             canvasPage,
		generation:       1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if !tester.Focused("Search repository assets") {
		t.Fatalf("repository asset search did not focus its input: %q", tester.Texts())
	}
	assertPaletteAssetListItem(t, tester, wantAsset, true)
	assertPaletteAssetListItem(t, tester, PaletteAsset{
		FileName: "archived.png", FilePath: archivedPath,
	}, true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "active-second.png"), true)
	assertPaletteAssetListItem(t, tester, PaletteAsset{
		FileName: "trashed.png", FilePath: trashedPath,
	}, false)
	if desktop.paletteAssetSearch.total != 3 {
		t.Fatalf("repository search result total = %d; want 3 non-trashed rows", desktop.paletteAssetSearch.total)
	}

	tester.Type("active-first.png")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertPaletteRevealedDrawerAsset(t, desktop, tester, wantID, wantName)

}

func TestDesktopCommandPaletteAssetArrowNavigationAndComposition(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Arrow navigation", []paletteWorkspaceAsset{
		{name: "first.png"}, {name: "second.png"}, {name: "third.png"},
	})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assets := append([]PaletteAsset(nil), desktop.paletteAssetSearch.assets...)
	assertSelectedPaletteAsset(t, tester, assets[0])

	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if got := desktop.palette.assetNavigation.activeIndex; got != 1 {
		t.Fatalf("ArrowDown moved active asset index to %d; want 1", got)
	}
	assertSelectedPaletteAsset(t, tester, assets[1])
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertPaletteRevealedDrawerAsset(t, desktop, tester, mustPaletteAssetID(t, workspace, assets[1].FileName), assets[1].FileName)

	desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@") })
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assertSelectedPaletteAsset(t, tester, assets[0])
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	assertSelectedPaletteAsset(t, tester, assets[0])
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertPaletteRevealedDrawerAsset(t, desktop, tester, mustPaletteAssetID(t, workspace, assets[0].FileName), assets[0].FileName)

	desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@") })
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	for range len(assets) + 2 {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	assertSelectedPaletteAsset(t, tester, assets[len(assets)-1])
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	last := assets[len(assets)-1].FileName
	assertPaletteRevealedDrawerAsset(t, desktop, tester, mustPaletteAssetID(t, workspace, last), last)
	before := slices.Clone(desktop.canvasDrawers.assetsSelection)
	desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@") })
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	tester.Compose("候補", 2)
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if got := desktop.palette.assetNavigation.activeIndex; got != 0 {
		t.Fatalf("ArrowDown during IME composition moved active index to %d; want 0", got)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if !slices.Equal(desktop.canvasDrawers.assetsSelection, before) || !desktop.palette.Open {
		t.Fatalf("composing arrow/Enter selected=%v paletteOpen=%t; composition must remain in the editor", desktop.canvasDrawers.assetsSelection, desktop.palette.Open)
	}
}

func TestDesktopCommandPalettePointerAndKeyboardSelection(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Pointer palette", []paletteWorkspaceAsset{
		{name: "first.png"}, {name: "second.png"}, {name: "third.png"},
	})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	tester.Type("@")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assets := append([]PaletteAsset(nil), desktop.paletteAssetSearch.assets...)
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])
	assertActivePaletteAsset(t, desktop, tester, assets, 0)
	reopen := func() {
		tester.MoveTo(ui.Point{X: 0, Y: 0})
		desktop.page, desktop.selectedID = canvasPage, 0
		desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@") })
		tester.Frame()
		awaitPaletteAssets(t, desktop, tester, dispatcher)
		assertPaletteAssetsInsideViewport(t, tester, assets[:3])
		assertActivePaletteAsset(t, desktop, tester, assets, 0)
	}
	hover := func(index int) {
		hoverPaletteAsset(t, tester, assets[index])
		assertActivePaletteAsset(t, desktop, tester, assets, index)
	}
	choose := func(index int) {
		t.Helper()
		name := assets[index].FileName
		assertPaletteRevealedDrawerAsset(t, desktop, tester, mustPaletteAssetID(t, workspace, name), name)
	}

	hover(1)
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	assertActivePaletteAsset(t, desktop, tester, assets, 2)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	choose(2)

	reopen()
	hover(2)
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	assertActivePaletteAsset(t, desktop, tester, assets, 1)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	choose(1)

	reopen()
	hover(2)
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	assertActivePaletteAsset(t, desktop, tester, assets, 1)
	hover(2)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	choose(2)

	reopen()
	hover(1)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	choose(1)

	reopen()
	clickPaletteAsset(t, tester, assets[2])
	tester.Frame()
	choose(2)
}

func TestDesktopActivePaletteAssetsRespectCombinedFiltersAndWorkspaceChanges(t *testing.T) {
	workspace, ids := loadPaletteWorkspace(t, "Filtered palette", []paletteWorkspaceAsset{
		{name: "paired-first.png", tags: []string{"Other"}},
		{name: "paired-target.png", pairedWith: "paired-first.png", tags: []string{"Target"}},
		{name: "unpaired-other.png", tags: []string{"Other"}},
		{name: "unpaired-missing.png", missing: true, tags: []string{"Target"}},
		{name: "archived.png", archived: true, tags: []string{"Target"}},
		{name: "trashed.png", trashed: true, tags: []string{"Target"}},
	})
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	dispatcher := attachPaletteTestDispatcher(t, desktop)
	targetTag := tagFilterKeyForName(t, desktop.tagFilterCatalog, "Target")
	assertActivePaletteAssetNames(t, desktop, "paired-first.png", "paired-target.png", "unpaired-missing.png", "unpaired-other.png")

	desktop.pairingFilter = pairingPaired
	assertActivePaletteAssetNames(t, desktop, "paired-first.png", "paired-target.png")
	desktop.pairingFilter = pairingUnpaired
	assertActivePaletteAssetNames(t, desktop, "unpaired-missing.png", "unpaired-other.png")
	desktop.pairingFilter = pairingAll
	desktop.availabilityFilter = availabilityMissingActive
	assertActivePaletteAssetNames(t, desktop, "unpaired-missing.png")
	desktop.availabilityFilter = availabilityAllActive
	desktop.tagFilterKey = targetTag
	assertActivePaletteAssetNames(t, desktop, "paired-target.png", "unpaired-missing.png")
	desktop.pairingFilter = pairingPaired
	assertActivePaletteAssetNames(t, desktop, "paired-target.png")
	desktop.pairingFilter = pairingUnpaired
	desktop.availabilityFilter = availabilityMissingActive
	assertActivePaletteAssetNames(t, desktop, "unpaired-missing.png")

	filteredAsset, _ := desktop.activePaletteAssets()
	if len(filteredAsset) != 1 || ids[filteredAsset[0].FileName] == 0 {
		t.Fatalf("combined pairing/availability/tag filter results = %#v", filteredAsset)
	}
	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester := ui.NewTester(desktop.View, float32(1000), float32(700))
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	for _, name := range []string{"paired-first.png", "paired-target.png", "unpaired-missing.png", "unpaired-other.png", "archived.png"} {
		assertPaletteAssetListItem(t, tester, paletteAssetFromRepositorySnapshot(t, workspace, name), true)
	}
	assertPaletteAssetListItem(t, tester, PaletteAsset{FileName: "trashed.png", FilePath: filepath.Join(workspace.Repository.Path, "trashed.png")}, false)
	replacePaletteTestQuery(tester, "@unpaired-missing.png")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "unpaired-missing.png"), true)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertPaletteRevealedDrawerAsset(t, desktop, tester, ids["unpaired-missing.png"], "unpaired-missing.png")

	desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey = pairingUnpaired, availabilityMissingActive, targetTag
	desktop.selectedID = 0
	desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@paired-target.png") })
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-target.png"), true)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != ids["paired-target.png"] || desktop.page != canvasPage || desktop.canvasDrawers.assetsActive {
		t.Fatalf("linked hit did not select the Canvas card: selection=%d drawer active=%t", desktop.selectedID, desktop.canvasDrawers.assetsActive)
	}
	desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@unpaired-other.png") })
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertPaletteRevealedDrawerAsset(t, desktop, tester, ids["unpaired-other.png"], "unpaired-other.png")
	if desktop.pairingFilter != pairingAll || desktop.availabilityFilter != availabilityAllActive || desktop.tagFilterKey != 0 {
		t.Fatal("revealing a filtered asset did not clear filters that hide it")
	}

	otherWorkspace, otherIDs := loadPaletteWorkspace(t, "Switched palette", []paletteWorkspaceAsset{
		{name: "other-first.png"}, {name: "other-second.png"},
	})
	desktop.page = canvasPage
	desktop.selectedID = 0
	desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey = pairingAll, availabilityAllActive, 0
	desktop.runOnUI(func() { desktop.openCommandPaletteWithQueryOnUI("@paired-first.png") })
	tester.Frame()
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-first.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, otherWorkspace, "other-first.png"), false)
	desktop.workspace = otherWorkspace
	desktop.generation++
	desktop.bumpPaletteContextOnUI()
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(otherWorkspace.Assets)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != 0 || len(desktop.canvasDrawers.assetsSelection) != 0 || !desktop.palette.Open || desktop.page != canvasPage {
		t.Fatalf("Enter across workspace change selected=%d drawer=%v open=%t page=%v; stale results must not activate", desktop.selectedID, desktop.canvasDrawers.assetsSelection, desktop.palette.Open, desktop.page)
	}
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	if desktop.paletteAssetSearch.total != 0 {
		t.Fatalf("old query matched host path text after repository switch: total=%d", desktop.paletteAssetSearch.total)
	}
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, otherWorkspace, "other-first.png"), false)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-target.png"), false)
	replacePaletteTestQuery(tester, "@other-first.png")
	awaitPaletteAssets(t, desktop, tester, dispatcher)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	assertPaletteRevealedDrawerAsset(t, desktop, tester, otherIDs["other-first.png"], "other-first.png")
}
