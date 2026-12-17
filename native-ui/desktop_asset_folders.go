package nativeui

import (
	"context"
	"log"
	"os"

	"loom/internal/service"
	"loom/internal/store"
)

type assetFolderView struct {
	path            string
	mount           *os.Root
	revealID        int64
	dirs            []string
	rows            []service.LibraryRow
	deck            []int64
	order           folderAssetOrder
	pending         bool
	failed          bool
	cancel          context.CancelFunc
	pendingMetadata map[int64]inspectorRecord
	pendingMoves    []assetFolderPathChange
}

func (d *Desktop) changeAssetFolderOnUI(path string) {
	if d.closed || d.loading || d.page != assetsPage && !(d.canvasDrawersAvailableOnUI() && d.canvasDrawers.assetsOpen) || d.workspace == nil || d.dispatcher == nil || d.lightbox != nil || d.assetLifecycleCommandID != 0 || d.arrangeCommandID != 0 {
		return
	}
	if d.loadAssetFolderOnUI(path) {
		if d.page == assetsPage {
			d.selectAssetOnUI(0)
		} else {
			d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor = nil, 0
		}
	}
}

func (d *Desktop) loadAssetFolderOnUI(path string) bool {
	done := d.trackNoOwnerWork()
	if done == nil {
		return false
	}
	d.clearAssetsPostersOnUI()
	d.resetAssetFolderOnUI()
	ctx, cancel := context.WithCancel(context.Background())
	folder := &assetFolderView{path: path, pending: true, cancel: cancel}
	d.assetFolder = folder
	repo, generation := d.workspace.Repository.Path, d.generation
	go func() {
		defer done()
		// Keep the mount pinned until folder cancellation, even if a
		// queued UI callback is dropped. A replaced directory cannot reuse
		// the identity of an object that still has an open handle.
		mount, _ := store.OpenMountedDirectory(repo, path)
		if mount != nil {
			pinned := mount
			context.AfterFunc(ctx, func() { _ = pinned.Close() })
		}
		listing, err := service.DiscoverAssetFolder(ctx, repo, path)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			cancel()
			mount = nil
		}
		d.dispatch(generation, func() {
			d.finishAssetFolderLoadOnUI(repo, folder, listing, mount, err)
		})
	}()
	return true
}

func (d *Desktop) finishAssetFolderLoadOnUI(repo string, folder *assetFolderView, listing service.AssetFolderListing, mount *os.Root, err error) {
	if d.assetFolder != folder {
		return
	}
	folder.pending = false
	folder.failed = err != nil
	updateInspectorRows(listing.Rows, folder.pendingMetadata)
	folder.pendingMetadata = nil
	moves := folder.pendingMoves
	folder.pendingMoves = nil
	if err != nil {
		log.Printf("loom: load asset folder: %v", err)
		if d.page == assetsPage {
			d.selectAssetOnUI(0)
		} else {
			d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor = nil, 0
		}
		return
	}
	folder.path, folder.dirs, folder.rows, folder.deck = listing.RelPath, listing.Dirs, listing.Rows, listing.Deck
	folder.mount = mount
	for _, move := range moves {
		folder.applyPathChange(repo, move)
	}
	shown := make(map[int64]bool, len(folder.rows))
	for _, row := range folder.rows {
		shown[row.ID] = true
	}
	if d.page == assetsPage && d.selectedID > 0 && !shown[d.selectedID] {
		d.selectAssetOnUI(0)
	} else {
		d.pruneDrawerSelectionAfterReloadOnUI()
	}
}

func (d *Desktop) resetAssetFolderOnUI() {
	d.cancelAssetFolderRevealOnUI()
	if d.assetFolder != nil {
		d.resetAssetListSelectionOnUI()
		d.clearAssetsPostersOnUI()
		d.deferUIEffect(d.assetFolder.cancel)
		d.assetFolder = nil
	}
}

func (d *Desktop) showAllAssetsOnUI() {
	if d.assetFolder == nil {
		return
	}
	d.resetAssetFolderOnUI()
	if d.page == canvasPage {
		d.pruneDrawerAssetSelectionOnUI()
	} else {
		d.selectAssetOnUI(0)
	}
}

func (d *Desktop) assetSelectionRowsOnUI() []service.LibraryRow {
	if d.page == assetsPage && d.assetFolder != nil {
		return d.assetFolder.rows
	}
	return d.workspace.assetSnapshot(d.assetStatus)
}
