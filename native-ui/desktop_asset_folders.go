package nativeui

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

type assetFolderView struct {
	preserveMenuSelection bool
	path                  string
	mount                 *os.Root
	revealID              int64
	dirs                  []string
	rows                  []service.LibraryRow
	deck                  []int64
	order                 folderAssetOrder
	pending               bool
	failed                bool
	cancel                context.CancelFunc
	pendingMetadata       map[int64]inspectorRecord
	pendingMoves          []assetFolderPathChange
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
	preserve := d.assetFolder.preserveMenuSelection
	extras, anchor := d.selectedAssetIDs, d.assetSelectionAnchor
	d.resetAssetFolderOnUI()
	if preserve {
		d.selectedAssetIDs, d.assetSelectionAnchor = extras, anchor
		d.pruneAssetListSelectionOnUI()
		return
	}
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
	renderAssetFolderEntries(c, folder, actions, theme)
}

func renderAssetFolderEntries(c *ui.Context, folder *assetFolderView, actions workspaceActions, theme *ui.Theme) {
	renderAssetFolderBreadcrumbs(c, folder.path, actions, theme)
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
			path := filepath.Join(folder.path, dir)
			button := ui.Button(c.Key(dir), dir).Label("Folder: " + dir).FillWidth()
			if actions.AssetFolderDrop != nil {
				actions.AssetFolderDrop(button, path)
			}
			if button.Clicked() {
				actions.ChangeAssetFolder(path)
			}
		}
	}
}

func renderAssetFolderBreadcrumbs(c *ui.Context, path string, actions workspaceActions, theme *ui.Theme) {
	if path == "" {
		ui.Text(c, "Repository root").FontWeight(650)
		return
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	ui.Row(c).FillWidth().Wrap().Gap(4).AlignItems(ui.Center).Label("Folder path").Role(ui.RoleGroup).Children(func() {
		link := func(name, label, target string) {
			button := ui.Button(c.Key(target), name).Label(label).MaxWidth(180).MinWidth(0)
			if actions.AssetFolderDrop != nil {
				actions.AssetFolderDrop(button, target)
			}
			if button.Clicked() {
				actions.ChangeAssetFolder(target)
			}
		}
		link("Repository root", "Repository root", "")
		ancestor := ""
		for index, name := range parts {
			ui.Text(c, "/").TextColor(theme.TextMuted)
			ancestor = filepath.Join(ancestor, name)
			if index == len(parts)-1 {
				ui.Text(c, name).FontWeight(650).MaxWidth(180).SingleLine().TruncateMiddle()
			} else {
				link(name, "Folder path: "+filepath.ToSlash(ancestor), ancestor)
			}
		}
	})
}
