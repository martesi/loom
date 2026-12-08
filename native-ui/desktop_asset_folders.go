package nativeui

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"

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
	pending         bool
	failed          bool
	cancel          context.CancelFunc
	pendingMetadata map[int64]inspectorRecord
}

func (d *Desktop) changeAssetFolderOnUI(path string) {
	if d.closed || d.loading || d.page != assetsPage || d.workspace == nil || d.dispatcher == nil || d.lightbox != nil || d.assetLifecycleCommandID != 0 {
		return
	}
	if d.loadAssetFolderOnUI(path) {
		d.selectAssetOnUI(0)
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
		listing, rows, err := loadAssetFolder(ctx, repo, path)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			cancel()
			mount = nil
		}
		d.dispatch(generation, func() {
			if d.assetFolder != folder {
				return
			}
			folder.pending = false
			folder.failed = err != nil
			updateInspectorRows(rows, folder.pendingMetadata)
			folder.pendingMetadata = nil
			if err != nil {
				log.Printf("loom: load asset folder: %v", err)
				if d.page == assetsPage {
					d.selectAssetOnUI(0)
				}
				return
			}
			folder.path, folder.dirs, folder.rows = listing.RelPath, listing.Dirs, rows
			folder.mount = mount
			shown := make(map[int64]bool, len(rows))
			for _, row := range rows {
				shown[row.ID] = true
			}
			for _, asset := range listing.Files {
				if shown[asset.ID] {
					folder.deck = append(folder.deck, asset.ID)
				}
			}
			if d.page == assetsPage && d.selectedID > 0 && !shown[d.selectedID] {
				d.selectAssetOnUI(0)
			}
		})
	}()
	return true
}

func loadAssetFolder(ctx context.Context, repo, path string) (*service.DirListing, []service.LibraryRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	listing, err := (&service.ImageService{}).ListDirectory(repo, path)
	if err != nil {
		return nil, nil, err
	}
	if len(listing.Files) == 0 {
		return listing, nil, ctx.Err()
	}
	// The listing can register new media, so fetch rows after it returns.
	rows, err := service.ListImagesContext(ctx, repo, service.LibraryQuery{Status: "all"})
	if err != nil {
		return nil, nil, err
	}
	inFolder := make(map[int64]bool, len(listing.Files))
	for _, asset := range listing.Files {
		inFolder[asset.ID] = true
	}
	return listing, slices.DeleteFunc(rows, func(row service.LibraryRow) bool {
		return row.Trashed || !inFolder[row.ID]
	}), nil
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
	if d.assetFolder != nil {
		d.resetAssetFolderOnUI()
		d.selectAssetOnUI(0)
	}
}

func (d *Desktop) assetSelectionRowsOnUI() []service.LibraryRow {
	if d.page == assetsPage && d.assetFolder != nil {
		return d.assetFolder.rows
	}
	return d.workspace.assetSnapshot(d.assetStatus)
}

func renderAssetFolderNavigation(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	folder := actions.AssetFolder
	if actions.ChangeAssetFolder == nil || actions.ShowAllAssets == nil {
		return
	}
	if folder == nil {
		if ui.Button(c, "Folders").Clicked() {
			actions.ChangeAssetFolder("")
		}
		return
	}
	if ui.Button(c, "All assets").Clicked() {
		actions.ShowAllAssets()
	}
	if folder.path == "" {
		ui.Text(c, "Repository root").FontWeight(650)
	} else {
		ui.Text(c, filepath.ToSlash(folder.path)).FontWeight(650).SingleLine().TruncateMiddle()
		if ui.Button(c, "Parent folder").Clicked() {
			parent := filepath.Dir(folder.path)
			if parent == "." {
				parent = ""
			}
			actions.ChangeAssetFolder(parent)
		}
	}
	switch {
	case folder.pending:
		ui.Text(c, "Loading folder…").TextColor(theme.TextMuted)
	case folder.failed:
		ui.Text(c, "Folder could not be opened.").TextColor(theme.TextMuted)
		if ui.Button(c, "Retry folder").Clicked() {
			actions.ChangeAssetFolder(folder.path)
		}
	default:
		if actions.NewAssetFolder != nil && ui.Button(c, "New folder").Clicked() {
			actions.NewAssetFolder()
		}
		for _, dir := range folder.dirs {
			if ui.Button(c.Key(dir), dir).Label("Folder: " + dir).FillWidth().Clicked() {
				actions.ChangeAssetFolder(filepath.Join(folder.path, dir))
			}
		}
	}
}
