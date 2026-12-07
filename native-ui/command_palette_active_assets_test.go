package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoapp"
	"loom/internal/store"
)

func TestDesktopCommandPaletteBrowsesLoadedActiveAssets(t *testing.T) {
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

	workspace, err := LoadWorkspace(repoapp.Repository{Path: repositoryPath, Name: "Active assets palette"})
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Assets) != 2 {
		t.Fatalf("loaded active asset count = %d, want 2: %#v", len(workspace.Assets), workspace.Assets)
	}
	wantID, wantName := workspace.Assets[0].ID, workspace.Assets[0].FileName
	wantAsset := paletteAssetFromWorkspace(t, workspace, wantName)
	desktop := &Desktop{
		workspace:        workspace,
		page:             canvasPage,
		generation:       1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	if !tester.Focused("Browse active assets") {
		t.Fatalf("active asset browse did not focus its input: %q", tester.Texts())
	}
	assertPaletteAssetListItem(t, tester, wantAsset, true)
	assertPaletteAssetListItem(t, tester, PaletteAsset{
		FileName: "archived.png", FilePath: archivedPath,
	}, false)
	assertPaletteAssetListItem(t, tester, PaletteAsset{
		FileName: "trashed.png", FilePath: trashedPath,
	}, false)
	if _, ok := tester.AccessByRole(ui.RoleStatus, "Showing active assets from the current workspace. Text search is unavailable."); !ok {
		t.Fatalf("active asset browse results = %q", tester.Texts())
	}

	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.palette.Open || desktop.page != assetsPage || desktop.selectedID != wantID {
		t.Fatalf("initial Enter left open=%t page=%v selected=%d, want Assets page and active asset %q (%d)",
			desktop.palette.Open, desktop.page, desktop.selectedID, wantName, wantID)
	}

	desktop.palette = CommandPaletteState{Open: true, Query: "@active"}
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleStatus, "Asset search is unavailable in this native window."); !ok {
		t.Fatalf("non-empty asset search did not stay explicitly unavailable: %q", tester.Texts())
	}
	assertPaletteAssetListItem(t, tester, wantAsset, false)
}

func TestDesktopCommandPaletteAssetArrowNavigationAndComposition(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Arrow navigation", []paletteWorkspaceAsset{
		{name: "first.png"}, {name: "second.png"}, {name: "third.png"},
	})
	assets := paletteAssetsForWorkspace(workspace)
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	assertSelectedPaletteAsset(t, tester, assets[0])

	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if got := desktop.palette.assetNavigation.activeIndex; got != 1 {
		t.Fatalf("ArrowDown moved active asset index to %d; want 1", got)
	}
	assertSelectedPaletteAsset(t, tester, assets[1])
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != mustPaletteAssetID(t, workspace, assets[1].FileName) || desktop.page != assetsPage {
		t.Fatalf("ArrowDown then Enter selected=%d page=%v; want second asset on Assets page", desktop.selectedID, desktop.page)
	}

	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester.Frame()
	assertSelectedPaletteAsset(t, tester, assets[0])
	tester.Key(0, ui.KeyUp)
	tester.Frame()
	assertSelectedPaletteAsset(t, tester, assets[0])
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != mustPaletteAssetID(t, workspace, assets[0].FileName) {
		t.Fatalf("ArrowUp at the first asset selected %d; want first asset", desktop.selectedID)
	}

	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester.Frame()
	for range len(assets) + 2 {
		tester.Key(0, ui.KeyDown)
		tester.Frame()
	}
	assertSelectedPaletteAsset(t, tester, assets[len(assets)-1])
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != mustPaletteAssetID(t, workspace, assets[len(assets)-1].FileName) {
		t.Fatalf("ArrowDown past the last asset selected %d; want last asset", desktop.selectedID)
	}

	desktop.selectedID = 0
	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester.Frame()
	tester.Compose("候補", 2)
	tester.Key(0, ui.KeyDown)
	tester.Frame()
	if got := desktop.palette.assetNavigation.activeIndex; got != 0 {
		t.Fatalf("ArrowDown during IME composition moved active index to %d; want 0", got)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != 0 || !desktop.palette.Open {
		t.Fatalf("composing arrow/Enter selected=%d paletteOpen=%t; composition must remain in the editor", desktop.selectedID, desktop.palette.Open)
	}
}

func TestDesktopCommandPalettePointerAndKeyboardSelection(t *testing.T) {
	workspace, _ := loadPaletteWorkspace(t, "Pointer palette", []paletteWorkspaceAsset{
		{name: "first.png"}, {name: "second.png"}, {name: "third.png"},
	})
	assets := paletteAssetsForWorkspace(workspace)
	desktop := &Desktop{
		workspace: workspace, page: canvasPage, generation: 1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	assertPaletteAssetsInsideViewport(t, tester, assets[:3])
	assertActivePaletteAsset(t, desktop, tester, assets, 0)
	reopen := func() {
		tester.Move(0, 0)
		desktop.page, desktop.selectedID = canvasPage, 0
		desktop.palette = CommandPaletteState{Open: true, Query: "@"}
		tester.Frame()
		assertPaletteAssetsInsideViewport(t, tester, assets[:3])
		assertActivePaletteAsset(t, desktop, tester, assets, 0)
	}
	hover := func(index int) {
		hoverPaletteAsset(t, tester, assets[index])
		assertActivePaletteAsset(t, desktop, tester, assets, index)
	}
	choose := func(index int) {
		if got, want := desktop.selectedID, mustPaletteAssetID(t, workspace, assets[index].FileName); got != want {
			t.Fatalf("selected asset ID %d; want %d (%s)", got, want, assets[index].FileName)
		}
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
	tester := ui.NewTester(desktop.View, 1000, 700)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "unpaired-missing.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-target.png"), false)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "unpaired-other.png"), false)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != ids["unpaired-missing.png"] || desktop.page != assetsPage {
		t.Fatalf("selection after combined filters = %d page=%v; want missing filtered asset %d", desktop.selectedID, desktop.page, ids["unpaired-missing.png"])
	}

	desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey = pairingPaired, availabilityAllActive, targetTag
	desktop.selectedID = 0
	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester.Frame()
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-target.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "unpaired-missing.png"), false)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != ids["paired-target.png"] {
		t.Fatalf("selection after filter change = %d; want paired target %d", desktop.selectedID, ids["paired-target.png"])
	}

	otherWorkspace, otherIDs := loadPaletteWorkspace(t, "Switched palette", []paletteWorkspaceAsset{
		{name: "other-first.png"}, {name: "other-second.png"},
	})
	otherAssets := paletteAssetsForWorkspace(otherWorkspace)
	desktop.page = canvasPage
	desktop.selectedID = 0
	desktop.pairingFilter, desktop.availabilityFilter, desktop.tagFilterKey = pairingAll, availabilityAllActive, 0
	desktop.palette = CommandPaletteState{Open: true, Query: "@"}
	tester.Frame()
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-first.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, otherWorkspace, "other-first.png"), false)
	desktop.workspace = otherWorkspace
	desktop.generation++
	desktop.tagFilterCatalog = buildAssetTagFilterCatalog(otherWorkspace.Assets)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != 0 || !desktop.palette.Open || desktop.page != canvasPage {
		t.Fatalf("Enter across workspace change selected=%d open=%t page=%v; stale results must not activate", desktop.selectedID, desktop.palette.Open, desktop.page)
	}
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, otherWorkspace, "other-first.png"), true)
	assertPaletteAssetListItem(t, tester, paletteAssetFromWorkspace(t, workspace, "paired-target.png"), false)
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.selectedID != otherIDs[otherAssets[0].FileName] || desktop.page != assetsPage {
		t.Fatalf("selection after workspace change = %d page=%v; want first active result %q (%d)", desktop.selectedID, desktop.page, otherAssets[0].FileName, otherIDs[otherAssets[0].FileName])
	}
}

type paletteWorkspaceAsset struct {
	name       string
	pairedWith string
	tags       []string
	archived   bool
	trashed    bool
	missing    bool
}

func loadPaletteWorkspace(t *testing.T, name string, fixtures []paletteWorkspaceAsset) (*WorkspaceData, map[string]int64) {
	t.Helper()
	isolateConfigDir(t)
	repositoryPath := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	for index, fixture := range fixtures {
		writePNG(t, filepath.Join(repositoryPath, fixture.name), color.RGBA{R: uint8(40 + index*25), A: 255})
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
	imageIDs := make(map[string]int64, len(images))
	for _, image := range images {
		imageIDs[filepath.Base(image.FilePath)] = image.ID
	}
	for _, fixture := range fixtures {
		id := imageIDs[fixture.name]
		if id == 0 {
			_ = repository.Close()
			t.Fatalf("fixture image %q was not registered", fixture.name)
		}
		if fixture.archived {
			if err := repository.SetArchived(id, true); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
		if fixture.trashed {
			if err := repository.SetTrashed(id, true); err != nil {
				_ = repository.Close()
				t.Fatal(err)
			}
		}
		for _, tagName := range fixture.tags {
			tagID, err := repository.FindOrCreateTag(tagName)
			if err != nil {
				_ = repository.Close()
				t.Fatalf("create fixture tag %q: %v", tagName, err)
			}
			if _, err := repository.AddImageTag(id, tagID); err != nil {
				_ = repository.Close()
				t.Fatalf("attach fixture tag %q to %q: %v", tagName, fixture.name, err)
			}
		}
		if fixture.pairedWith != "" {
			_, err := repository.DB.Exec(`INSERT INTO relationships (source_image_id, derived_image_id) VALUES (?, ?)`, imageIDs[fixture.pairedWith], id)
			if err != nil {
				_ = repository.Close()
				t.Fatalf("pair fixture images %q and %q: %v", fixture.pairedWith, fixture.name, err)
			}
		}
	}
	canonicalPath := repository.Path
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if fixture.missing {
			if err := os.Remove(filepath.Join(canonicalPath, fixture.name)); err != nil {
				t.Fatalf("remove missing fixture %q: %v", fixture.name, err)
			}
		}
	}
	workspace, err := LoadWorkspace(repoapp.Repository{Path: canonicalPath, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return workspace, imageIDs
}

func assertActivePaletteAssetNames(t *testing.T, desktop *Desktop, want ...string) {
	t.Helper()
	assets, _ := desktop.activePaletteAssets()
	got := make([]string, len(assets))
	for index, asset := range assets {
		got[index] = asset.FileName
	}
	sort.Strings(got)
	sort.Strings(want)
	if len(got) != len(want) {
		t.Fatalf("active palette assets = %v, want %v", got, want)
	}
	for index := range got {
		if got[index] != want[index] {
			t.Fatalf("active palette assets = %v, want %v", got, want)
		}
	}
}

func paletteAssetsForWorkspace(workspace *WorkspaceData) []PaletteAsset {
	desktop := &Desktop{workspace: workspace, tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets)}
	assets, _ := desktop.activePaletteAssets()
	return assets
}

func assertSelectedPaletteAsset(t *testing.T, tester *ui.Tester, asset PaletteAsset) {
	t.Helper()
	name := paletteAssetListItemName(asset)
	option, ok := tester.AccessByRole(ui.RoleListItem, name)
	if !ok || !option.Selected {
		t.Fatalf("palette option %q selected=%t found=%t; accessibility tree=%q", name, option.Selected, ok, tester.Texts())
	}
}

func assertPaletteAssetListItem(t *testing.T, tester *ui.Tester, asset PaletteAsset, wantPresent bool) {
	t.Helper()
	name := paletteAssetListItemName(asset)
	_, found := tester.AccessByRole(ui.RoleListItem, name)
	if found != wantPresent {
		t.Fatalf("palette option %q found=%t; want found=%t; accessibility tree=%q", name, found, wantPresent, tester.Texts())
	}
}

func paletteAssetListItemName(asset PaletteAsset) string {
	return asset.FileName + ", " + asset.FilePath
}

func paletteAssetFromWorkspace(t *testing.T, workspace *WorkspaceData, fileName string) PaletteAsset {
	t.Helper()
	for _, row := range workspace.Assets {
		if row.FileName == fileName {
			return PaletteAsset{FileName: row.FileName, FilePath: row.FilePath}
		}
	}
	t.Fatalf("palette fixture asset %q not found in workspace", fileName)
	return PaletteAsset{}
}

func mustPaletteAssetID(t *testing.T, workspace *WorkspaceData, fileName string) int64 {
	t.Helper()
	for _, asset := range workspace.Assets {
		if asset.FileName == fileName {
			return asset.ID
		}
	}
	t.Fatalf("asset %q not found in workspace", fileName)
	return 0
}
