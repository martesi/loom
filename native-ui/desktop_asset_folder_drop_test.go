package nativeui

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"loom/internal/service"
)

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
