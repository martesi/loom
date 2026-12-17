package nativeui

import (
	"context"
	"log"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type assetFolderReveal struct {
	workspace   *WorkspaceData
	owner       *inspectorState
	scope       inspectorScope
	revision    uint64
	source      assetFileSource
	path        string
	cancel      context.CancelFunc
	assetMenuID int64
	relation    inspectorRelationScope
	trigger     ui.Element
}

func (d *Desktop) assetFolderRevealTargetOnUI() (inspectorScope, string) {
	scope := d.inspectorScopeOnUI()
	if len(scope.ids) != 1 || !d.inspectorReadableFileSelectionOnUI() || d.folderCreate != nil ||
		d.mediaPickerPending {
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

func (d *Desktop) allowedAssetFolderRevealOnUI(owner *inspectorState) (inspectorScope, string) {
	scope, path := d.assetFolderRevealTargetOnUI()
	if path == "" || d.assetFolderReveal != nil || d.assetFolderMovePendingOnUI() || d.inspector != owner ||
		owner != nil && (owner.busy || !owner.scope.matches(scope)) {
		return inspectorScope{}, ""
	}
	return scope, path
}

func (d *Desktop) showInAssetFolderOnUI(owner *inspectorState) {
	scope, path := d.allowedAssetFolderRevealOnUI(owner)
	if path != "" {
		d.startAssetFolderRevealOnUI(owner, scope, path, 0)
	}
}

func (d *Desktop) startAssetFolderRevealOnUI(owner *inspectorState, scope inspectorScope, path string, assetMenuID int64, trigger ...ui.Element) {
	var focus ui.Element
	if len(trigger) > 0 {
		focus = trigger[0]
	}
	d.startAssetFolderRevealWorkOnUI(&assetFolderReveal{
		trigger:   focus,
		workspace: d.workspace, owner: owner, scope: scope, path: path,
		assetMenuID: assetMenuID,
	})
}

func (d *Desktop) startAssetFolderRevealWorkOnUI(request *assetFolderReveal) {
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	request.cancel = cancel
	request.revision = d.assetFileActionRevision
	request.source = d.assetFileSourceOnUI(request.scope.folder, request.scope.ids[0])
	d.assetFolderReveal = request
	scope := request.scope
	go func() {
		defer done()
		err := service.CheckAssetFileLocation(ctx, scope.path, scope.ids[0], request.path)
		d.dispatch(scope.generation, func() {
			d.finishAssetFolderRevealOnUI(ctx, request, err, false)
		})
	}()
}

func (d *Desktop) cancelAssetFolderRevealOnUI() {
	if request := d.assetFolderReveal; request != nil {
		d.assetFolderReveal = nil
		d.deferUIEffect(request.cancel)
	}
}

func (d *Desktop) finishAssetFolderRevealOnUI(ctx context.Context, request *assetFolderReveal, err error, launched bool) {
	if d.assetFolderReveal != request {
		return
	}
	_, path := d.assetFolderRevealTargetOnUI()
	current := d.inspectorScopeCurrentOnUI(request.scope)
	if request.relation.edge.ID != 0 {
		// Mode commits replace CanvasData without changing this relationship.
		relation := request.relation
		if d.workspace == request.workspace {
			relation.canvas, relation.revision = d.workspace.Canvas, d.paletteContextRevision
		}
		path, current = d.inspectorRelatedFolderTargetOnUI(relation, request.scope.ids[0])
	} else if request.assetMenuID != 0 {
		var scope inspectorScope
		if request.scope.drawer {
			scope, path = d.assetMenuRevealTargetForRowsOnUI(request.assetMenuID, d.assetMenuRowsForSurfaceOnUI(request.assetMenuID, true), true)
		} else {
			scope, path = d.assetMenuRevealTargetOnUI(request.assetMenuID)
		}
		current = request.scope.matches(scope)
	}
	if d.workspace != request.workspace || (!request.scope.drawer || request.owner != nil) && d.inspector != request.owner ||
		d.assetFileActionRevision != request.revision || path != request.path || !current ||
		d.assetFileSourceOnUI(request.scope.folder, request.scope.ids[0]) != request.source ||
		request.owner != nil && (request.owner.busy) {
		d.assetFolderReveal = nil
		d.deferUIEffect(request.cancel)
		return
	}
	if err == nil && !launched {
		// A stale proof must not open a window for a repository, drawer or
		// source that changed before the UI accepted its result.
		if done := d.trackNoOwnerWork(); done != nil {
			go func() {
				defer done()
				if err := ctx.Err(); err == nil {
					err := service.RevealInFileManager(request.path)
					d.dispatch(request.scope.generation, func() {
						d.finishAssetFolderRevealOnUI(ctx, request, err, true)
					})
				}
			}()
			return
		}
	}
	d.assetFolderReveal = nil
	d.deferUIEffect(request.cancel)
	if err != nil {
		log.Printf("native folder operation=reveal cause_type=%T", err)
		if d.revealNotice != nil && d.lightbox == nil {
			d.revealNotice.Set((revealErrorNotice{reason: revealFailureReason(err), generation: d.generation, trigger: request.trigger}).newOccurrence())
		}
	}
}

func (d *Desktop) assetFolderFocusCurrentOnUI() bool {
	return d.assetFolderFocus != nil && d.assetFolder == d.assetFolderFocus && d.folderCreate == nil &&
		(d.assetFolderMutationReadyOnUI() || d.drawerAssetsVisibleOnUI())
}

func (d *Desktop) assetFolderRevealFocusIDOnUI() int64 {
	if d.assetFolderFocusCurrentOnUI() {
		return d.assetFolderFocus.revealID
	}
	return 0
}

func (d *Desktop) restoreAssetFolderFocusOnUI() {
	if folder := d.assetFolderFocus; folder != nil {
		if folder.revealID == 0 && d.assetFolderFocusCurrentOnUI() {
			if d.drawerAssetsVisibleOnUI() {
				d.canvasDrawers.assetsHandle.Focus()
			} else {
				d.pageFocus.Focus()
			}
		}
		folder.revealID = 0
		d.assetFolderFocus = nil
	}
}
