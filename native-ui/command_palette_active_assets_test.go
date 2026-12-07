package nativeui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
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
	for _, image := range images {
		switch filepath.Base(image.FilePath) {
		case "archived.png":
			archivedID = image.ID
		case "trashed.png":
			trashedID = image.ID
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
	desktop := &Desktop{
		workspace:        workspace,
		page:             canvasPage,
		generation:       1,
		palette:          CommandPaletteState{Open: true},
		tagFilterCatalog: buildAssetTagFilterCatalog(workspace.Assets),
	}
	tester := ui.NewTester(desktop.View, 1000, 700)
	tester.Type("@")
	if !tester.Focused("Browse active assets") || !tester.HasText(wantName) ||
		tester.HasText("archived.png") || tester.HasText("trashed.png") {
		t.Fatalf("active asset browse results = %q", tester.Texts())
	}
	if !tester.HasText("Text search is unavailable") {
		t.Fatalf("active-only search limit is not visible: %q", tester.Texts())
	}

	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if desktop.palette.Open || desktop.page != assetsPage || desktop.selectedID != wantID {
		t.Fatalf("initial Enter left open=%t page=%v selected=%d, want Assets page and active asset %q (%d)",
			desktop.palette.Open, desktop.page, desktop.selectedID, wantName, wantID)
	}

	desktop.palette = CommandPaletteState{Open: true, Query: "@active"}
	tester.Frame()
	if !tester.HasText("Asset search is unavailable in this native window.") {
		t.Fatalf("non-empty asset search did not stay explicitly unavailable: %q", tester.Texts())
	}
	if _, found := tester.AccessByRole(ui.RoleListItem, wantName); found {
		t.Fatalf("non-empty unavailable search emitted an asset option: %q", tester.Texts())
	}
}
