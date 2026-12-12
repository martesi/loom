package nativeui

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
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

func renderAssetFolderNavigation(actions workspaceActions, theme *ui.Theme) {
	folder := actions.AssetFolder
	if actions.ChangeAssetFolder == nil || actions.ShowAllAssets == nil {
		return
	}
	if folder == nil {
		ui.Button("Folders").OnClick(func() {
			actions.ChangeAssetFolder("")
		})
		return
	}
	ui.Button("All assets").OnClick(func() {
		actions.ShowAllAssets()
	})
	renderAssetFolderEntries(folder, actions, theme)
}

func renderAssetFolderEntries(folder *assetFolderView, actions workspaceActions, theme *ui.Theme) {
	renderAssetFolderBreadcrumbs(folder.path, actions, theme)
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch {
	case folder.pending:
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Loading folder…").Style(s.TextColor(theme.TextMuted))
	case folder.failed:
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Folder could not be opened.").Style(s.TextColor(theme.TextMuted))
		ui.Button("Retry folder").OnClick(func() {
			actions.ChangeAssetFolder(folder.path)
		})
	default:
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if actions.NewAssetFolder != nil {
			ui.Button("New folder").OnClick(func() {
				actions.NewAssetFolder()
			})
		}
		for _, dir := range folder.dirs {
			path := filepath.Join(folder.path, dir)
			button := ui.Button(dir).Key(dir).Label("Folder: " + dir).Style(s.Width(s.Fill))
			if actions.AssetFolderDrop != nil {
				actions.AssetFolderDrop(button, path)
			}
			button.OnClick(func() {
				actions.ChangeAssetFolder(path)
			})
		}
	}
}

func renderAssetFolderBreadcrumbs(path string, actions workspaceActions, theme *ui.Theme) {
	if path == "" {
		ui.Text("Repository root").Style(s.FontWeight(650))
		return
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center)).Label("Folder path").Role(ui.RoleGroup).Children(func() {
		link := func(name, label, target string) {
			button := ui.Button(name).Key(target).Label(label).Style(s.MaxWidth(180), s.MinWidth(0))
			if actions.AssetFolderDrop != nil {
				actions.AssetFolderDrop(button, target)
			}
			button.OnClick(func() {
				actions.ChangeAssetFolder(target)
			})
		}
		link("Repository root", "Repository root", "")
		ancestor := ""
		for index, name := range parts {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("/").Style(s.TextColor(theme.TextMuted))
			ancestor = filepath.Join(ancestor, name)
			if index == len(parts)-1 {
				ui.Text(name).Style(s.FontWeight(650), s.MaxWidth(180), s.SingleLine(true)).TruncateMiddle()
			} else {
				link(name, "Folder path: "+filepath.ToSlash(ancestor), ancestor)
			}
		}
	})
}
