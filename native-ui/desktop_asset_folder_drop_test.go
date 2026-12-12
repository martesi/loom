package nativeui

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func TestNativeFolderDropMovesAssetsFromFolderList(t *testing.T) {
	if !service.InspectorMoveSupported() {
		t.Skip("guarded move is not supported on this platform")
	}
	repo, images := seedAssetSortAssets(t)
	if err := os.Mkdir(filepath.Join(repo, "Album"), 0o755); err != nil {
		t.Fatal(err)
	}
	collision := filepath.Join(repo, "Album", "oldest.png")
	writePNG(t, collision, color.RGBA{R: 241, A: 255})
	original, err := os.ReadFile(collision)
	if err != nil {
		t.Fatal(err)
	}
	d, dispatcher, tester := openArchivedAssetBrowser(t, repo)
	openCatalogDrawer(t, tester)
	click := func(label string) {
		t.Helper()
		tester.Advance(time.Second)
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
	drag := func(name string, cancel bool) {
		t.Helper()
		card := requirePageButton(t, tester, d, canvasPage, assetListItemLabel(images[name].ID, name)).Bounds
		folder := requirePageButton(t, tester, d, canvasPage, "Folder: Album").Bounds
		if card.W <= 0 || card.H <= 0 || folder.W <= 0 || folder.H <= 0 {
			t.Fatalf("drag source or target is not visible: %#v %#v", card, folder)
		}
		x, y := folder.X+folder.W/2, folder.Y+folder.H/2
		tester.Press(ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}, 0)
		tester.MoveTo(ui.Point{X: x, Y: y})
		if cancel {
			tester.Key(0, ui.KeyEscape)
		}
		tester.Release(ui.Point{X: x, Y: y})
		tester.Frame()
	}
	awaitMove := func() {
		t.Helper()
		if d.assetFolderMove == nil {
			t.Fatal("the pointer drop did not dispatch a folder move")
		}
		awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolderMovePendingOnUI() }, nil, "folder move")
		tester.Frame()
	}
	requirePath := func(name, path string) {
		t.Helper()
		row, err := (&service.ImageService{}).GetImage(repo, images[name].ID)
		if err != nil || row == nil || row.FilePath != path {
			t.Fatalf("%s has wrong catalog path: %+v, %v", name, row, err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s has wrong physical path: %v", name, err)
		}
	}

	click("Folders")
	awaitRepositoryPhase(t, dispatcher, func() bool { return d.assetFolder != nil && d.assetFolder.pending }, nil, "repository root")
	tester.Frame()
	d.runOnUI(func() {
		for _, stale := range []assetFolderDrag{
			{workspace: &WorkspaceData{}, folder: d.assetFolder, generation: d.generation, revision: d.paletteContextRevision, id: images["newest.png"].ID},
			{workspace: d.workspace, folder: d.assetFolder, generation: d.generation + 1, revision: d.paletteContextRevision, id: images["newest.png"].ID},
		} {
			d.startAssetFolderMoveOnUI(stale, "Album")
		}
	})
	if d.assetFolderMove != nil {
		t.Fatal("drop from another repository or generation started a move")
	}
	click(assetListItemLabel(images["newest.png"].ID, "newest.png"))
	if err := testerClickWith(tester, ui.Ctrl, assetListItemLabel(images["oldest.png"].ID, "oldest.png")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	drag("newest.png", false)
	awaitMove()
	requirePath("newest.png", filepath.Join(repo, "Album", "newest.png"))
	if _, err := os.Stat(filepath.Join(repo, "newest.png")); !os.IsNotExist(err) {
		t.Fatalf("the moved asset still has its original path: %v", err)
	}
	requirePath("oldest.png", filepath.Join(repo, "oldest.png"))
	if current, err := os.ReadFile(collision); err != nil || !bytes.Equal(current, original) {
		t.Fatal("the move overwrote the existing destination file")
	}
	if !tester.HasText("1 of 2 assets moved. The destination already contains a file with the same name.") {
		t.Fatalf("partial result is not visible: %q", tester.Texts())
	}

	if _, found := tester.AccessNamed("Asset gallery view"); found {
		t.Fatal("Folders expose Gallery even though Wails only renders Gallery in All Assets")
	}
	previous := d.assetFolderMove
	drag("tie-a.png", true)
	if d.assetFolderMove != previous || !slices.Equal(d.canvasDrawers.assetsSelection, []int64{images["tie-a.png"].ID}) {
		t.Fatal("Escape did not cancel the folder move while keeping the dragged source selected")
	}
	requirePath("tie-a.png", filepath.Join(repo, "tie-a.png"))
	tester.Advance(time.Second)
	drag("tie-b.png", false)
	awaitMove()
	requirePath("tie-b.png", filepath.Join(repo, "Album", "tie-b.png"))
	requirePath("tie-a.png", filepath.Join(repo, "tie-a.png"))
	if d.assetFolderMove.notice != "1 of 1 assets moved." || tester.HasText("1 of 1 assets moved.") {
		t.Fatalf("successful move did not settle quietly: %q", tester.Texts())
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	awaitCanvasEdit(t, d, dispatcher, tester, "Undo complete.")
	requirePath("tie-b.png", filepath.Join(repo, "tie-b.png"))
	if d.assetFolderMove.notice != "1 of 1 assets moved." {
		t.Fatal("history feedback replaced the move outcome")
	}
}

func TestNativeFolderMoveReconcilesOpenAndPendingDestination(t *testing.T) {
	if !service.InspectorMoveSupported() {
		t.Skip("guarded move is not supported on this platform")
	}
	for _, pending := range []bool{false, true} {
		name := "already-open destination"
		if pending {
			name = "pending destination listing"
		}
		t.Run(name, func(t *testing.T) {
			repo, images := seedAssetSortAssets(t)
			album := filepath.Join(repo, "Album")
			if err := os.Mkdir(album, 0o755); err != nil {
				t.Fatal(err)
			}
			d, _, tester := openArchivedAssetBrowser(t, repo)
			openCatalogDrawer(t, tester)
			source := rowForName(d.workspace.Assets, "newest.png")
			snapshot, err := service.DiscoverAssetFolder(t.Context(), repo, "Album")
			if err != nil || len(snapshot.Rows) != 0 {
				t.Fatalf("expected a pre-move empty folder read: %+v, %v", snapshot.Rows, err)
			}
			state := &assetFolderMoveState{generation: d.generation, pending: true}
			folder := &assetFolderView{path: "Album", pending: true}
			d.runOnUI(func() {
				d.assetFolder, d.assetFolderMove = folder, state
				if !pending {
					d.finishAssetFolderLoadOnUI(repo, folder, snapshot, nil, nil)
				}
			})
			// The user did not reopen Folders after this unrelated file appeared.
			// Completing the move must not discover or register it.
			writePNG(t, filepath.Join(album, "unregistered.png"), color.RGBA{R: 20, A: 255})
			result := moveAssetToFolder(repo, assetFolderMoveFile{row: source, newPath: filepath.Join("Album", source.FileName)})
			if result.err != nil {
				t.Fatal(result.err)
			}
			d.runOnUI(func() {
				d.finishAssetFolderMoveOnUI(state, []assetFolderMoveResult{result})
				if pending {
					d.finishAssetFolderLoadOnUI(repo, folder, snapshot, nil, nil)
				}
			})
			tester.Frame()
			requirePageButton(t, tester, d, canvasPage, assetListItemLabel(images["newest.png"].ID, source.FileName))
			if len(folder.rows) != 1 || folder.rows[0].FilePath != filepath.Join(album, source.FileName) ||
				len(folder.deck) != 1 || folder.deck[0] != source.ID {
				t.Fatalf("destination did not publish exactly the moved row and deck: %+v, %v", folder.rows, folder.deck)
			}
			rows, err := service.ListImagesContext(t.Context(), repo, service.LibraryQuery{Status: "all"})
			if err != nil || len(rows) != len(images) {
				t.Fatalf("completion discovered unrelated files: rows=%d err=%v", len(rows), err)
			}
		})
	}
}
