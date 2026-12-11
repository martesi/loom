package nativeui

import (
	"context"
	"log"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type assetFolderReveal struct {
	workspace *WorkspaceData
	owner     *inspectorState
	scope     inspectorScope
	revision  uint64
	path      string
	cancel    context.CancelFunc
}

func (d *Desktop) assetFolderRevealTargetOnUI() (inspectorScope, string) {
	scope := d.inspectorScopeOnUI()
	if len(scope.ids) != 1 || !d.inspectorFileSelectionReadyOnUI() || d.folderCreate != nil ||
		d.promptLibrary.open || d.mediaPickerPending {
		return inspectorScope{}, ""
	}
	var asset service.LibraryRow
	if scope.folder != nil {
		i := slices.IndexFunc(scope.folder.rows, func(row service.LibraryRow) bool { return row.ID == scope.ids[0] })
		if i >= 0 {
			asset = scope.folder.rows[i]
		}
	} else {
		asset, _ = lightboxAsset(d.workspace, scope.ids[0])
	}
	if asset.Missing || asset.Trashed || asset.FilePath == "" {
		return inspectorScope{}, ""
	}
	return scope, asset.FilePath
}

func (d *Desktop) renderInspectorShowInFolders(c *ui.Context, owner *inspectorState) {
	if len(owner.records) != 1 {
		return
	}
	_, path := d.assetFolderRevealTargetOnUI()
	if ui.Button(c, "Show in Folders").
		Disabled(path == "" || owner.busy || owner.confirm || d.assetFolderReveal != nil || d.assetFolderMovePendingOnUI()).Clicked() {
		d.showInAssetFolderOnUI(owner)
	}
}

func (d *Desktop) showInAssetFolderOnUI(owner *inspectorState) {
	scope, path := d.assetFolderRevealTargetOnUI()
	if path == "" || d.assetFolderReveal != nil || d.assetFolderMovePendingOnUI() || d.palette.Open || d.inspector != owner ||
		owner != nil && (owner.busy || owner.confirm || !d.inspectorScopeCurrentOnUI(owner.scope)) {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	request := &assetFolderReveal{d.workspace, owner, scope, d.paletteContextRevision, path, cancel}
	d.assetFolderReveal = request
	go func() {
		defer done()
		location, err := service.LocateAssetFolder(ctx, scope.path, scope.ids[0], path)
		if location.Mount != nil {
			context.AfterFunc(ctx, func() { _ = location.Mount.Close() })
		}
		d.dispatch(scope.generation, func() {
			d.finishAssetFolderRevealOnUI(request, location, err)
		})
	}()
}

func (d *Desktop) cancelAssetFolderRevealOnUI() {
	if request := d.assetFolderReveal; request != nil {
		d.assetFolderReveal = nil
		d.deferUIEffect(request.cancel)
	}
}

func (d *Desktop) finishAssetFolderRevealOnUI(request *assetFolderReveal, location service.AssetFolderLocation, err error) {
	if d.assetFolderReveal != request {
		return
	}
	d.assetFolderReveal = nil
	_, path := d.assetFolderRevealTargetOnUI()
	if d.workspace != request.workspace || d.inspector != request.owner || d.palette.Open ||
		d.paletteContextRevision != request.revision || path != request.path || !d.inspectorScopeCurrentOnUI(request.scope) ||
		request.owner != nil && (request.owner.busy || request.owner.confirm) {
		d.deferUIEffect(request.cancel)
		return
	}
	if err != nil {
		d.deferUIEffect(request.cancel)
		log.Printf("native folder operation=reveal cause_type=%T", err)
		message := "Could not show the file in its folder. Check that it is still available."
		if request.owner != nil {
			request.owner.message = message
		} else {
			d.errorText = message
		}
		return
	}
	deck := make([]int64, 0, len(location.Rows))
	for _, row := range location.Rows {
		deck = append(deck, row.ID)
	}
	d.resetAssetFolderOnUI()
	d.assetFolder = &assetFolderView{path: location.Parent, dirs: location.Dirs, rows: location.Rows,
		deck: deck, mount: location.Mount, revealID: request.scope.ids[0], cancel: request.cancel}
	d.assetFolderFocus = d.assetFolder
	d.closeInspectorOnUI()
	d.changePageOnUI(assetsPage)
	d.selectAssetOnUI(request.scope.ids[0])
	d.bumpPaletteContextOnUI()
	if request.owner == nil {
		d.recordPaletteRecentOnUI("show-in-folders")
	}
}

func (d *Desktop) assetFolderFocusCurrentOnUI() bool {
	return d.assetFolderFocus != nil && d.assetFolder == d.assetFolderFocus &&
		d.folderCreate == nil && d.assetFolderMutationReadyOnUI()
}

func (d *Desktop) assetFolderRevealFocusIDOnUI() int64 {
	if d.assetFolderFocusCurrentOnUI() {
		return d.assetFolderFocus.revealID
	}
	return 0
}

func (d *Desktop) restoreAssetFolderFocusOnUI(c *ui.Context) {
	if folder := d.assetFolderFocus; folder != nil {
		if folder.revealID == 0 && d.assetFolderFocusCurrentOnUI() {
			d.pageFocus.Focus(c)
		}
		folder.revealID = 0
		d.assetFolderFocus = nil
	}
}
