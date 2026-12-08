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
	"loom/internal/service"
	"loom/internal/store"
)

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
		assetPath := filepath.Join(repositoryPath, fixture.name)
		if err := os.MkdirAll(filepath.Dir(assetPath), 0o755); err != nil {
			t.Fatal(err)
		}
		writePNG(t, assetPath, color.RGBA{R: uint8(40 + index*25), A: 255})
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
		imageIDs[image.FilePath] = image.ID
	}
	for _, fixture := range fixtures {
		id := imageIDs[filepath.Base(fixture.name)]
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

func paletteAssetFromRepositorySnapshot(t *testing.T, workspace *WorkspaceData, fileName string) PaletteAsset {
	t.Helper()
	for _, rows := range [][]service.LibraryRow{workspace.Assets, workspace.ArchivedAssets} {
		for _, row := range rows {
			if row.FileName == fileName {
				return PaletteAsset{FileName: row.FileName, FilePath: row.FilePath}
			}
		}
	}
	t.Fatalf("palette fixture asset %q not found in repository snapshot", fileName)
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
