package nativeui

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type inspectorRelationScope struct {
	workspace *WorkspaceData
	canvas    *service.CanvasData
	revision  uint64
	imageID   int64
	edge      service.RelationshipInfo
}

func (d *Desktop) currentInspectorRelationshipOnUI(s inspectorRelationScope) bool {
	if s.workspace == nil || s.workspace != d.workspace || s.canvas != d.workspace.Canvas ||
		s.revision != d.paletteContextRevision || !d.canvasDrawers.inspectorVisible || d.focusCanvas {
		return false
	}
	edge, found := canvasRelationship(s.canvas, s.edge.ID)
	if !found || edge != s.edge {
		return false
	}
	if s.imageID == 0 {
		return !d.inspectorUsesAssetsSelectionOnUI() && slices.Contains(d.selectedCanvasEdges, s.edge.ID)
	}
	owner := d.inspector
	return owner != nil && owner.docked && len(owner.scope.ids) == 1 && owner.scope.ids[0] == s.imageID &&
		d.inspectorScopeCurrentOnUI(owner.scope) && (edge.SourceImageID == s.imageID || edge.DerivedImageID == s.imageID)
}

func (d *Desktop) navigateInspectorRelatedAssetOnUI(relation inspectorRelationScope, endpoint int64) {
	if !d.currentInspectorRelationshipOnUI(relation) || d.arrangeCommandID != 0 ||
		endpoint != relation.edge.SourceImageID && endpoint != relation.edge.DerivedImageID {
		return
	}
	scope := d.canvasPointerScopeOnUI()
	if scope.canvas == nil || d.navigateCanvasEndpointOnUI(scope, endpoint) {
		return
	}
	if _, found := lightboxAsset(d.workspace, endpoint); !found || !d.setCanvasDrawerOpenOnUI(false, true) {
		return
	}
	d.resetAssetFolderOnUI()
	d.setAssetStatusOnUI(assetStatusAll)
	// Wails reveals the endpoint in an unfiltered Assets view even if the
	// current filters happen to include it.
	if clear := d.clearAssetFiltersActionOnUI(); clear != nil {
		clear()
	}
	if d.assetViews.session == d.repositorySessionID {
		d.assetViews.selected, d.assetViews.name, d.assetViews.feedback = defaultAssetSavedViews[0].ID, "", ""
	}
	d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor = []int64{endpoint}, endpoint
	d.canvasDrawers.assetsActive, d.canvasDrawers.assetsRevealID = true, endpoint
	d.bumpPaletteContextOnUI()
}

func (d *Desktop) inspectorRelatedFolderTargetOnUI(relation inspectorRelationScope, endpoint int64) (string, bool) {
	if !d.currentInspectorRelationshipOnUI(relation) || relation.imageID == 0 || endpoint == relation.imageID ||
		endpoint != relation.edge.SourceImageID && endpoint != relation.edge.DerivedImageID ||
		!d.assetFileActionReadyOnUI() || d.inspector == nil || d.inspector.busy {
		return "", false
	}
	row, found := lightboxAsset(d.workspace, endpoint)
	return row.FilePath, found && row.FilePath != "" && !row.Missing && !row.Trashed
}

func (d *Desktop) renderInspectorRelationshipRemoval(confirm inspectorRelationScope, clear func()) {
	if confirm.edge.ID == 0 {
		return
	}
	if !d.currentInspectorRelationshipOnUI(confirm) {
		return
	}
	open := ui.NewSignal(true)
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("Remove relationship?")
		ui.Column().Style(style.Width(330), style.Padding(16), style.Gap(8), style.Background(style.Palette.Surface)).Children(func() {
			ui.Text("Remove relationship?").Role(ui.RoleHeading).Style(style.FontWeight(650))
			ui.Text("Only the relationship will be removed. The assets and their metadata will remain.")
			ui.Row().Style(style.Gap(6)).Children(func() {
				ui.Button("Cancel").OnClick(func() {
					open.Set(false)
				})
				scope := d.canvasPointerScopeOnUI()
				ready := d.currentInspectorRelationshipOnUI(confirm) && d.canEditCanvasRelationshipsOnUI(scope)
				ui.Button("Remove relationship").Disabled(!ready).OnClick(func() {
					d.runOnUI(func() {
						current := d.canvasPointerScopeOnUI()
						if d.currentInspectorRelationshipOnUI(confirm) && d.canEditCanvasRelationshipsOnUI(current) {
							d.queueCanvasEditOnUI(canvasEditRequest{relationship: unlinkCanvasRelationship,
								edgeIDs: []int64{confirm.edge.ID}, revision: current.canvas.Layout.Revision})
							open.Set(false)
						}
					})
				})
			})
		})
	})
	d.watchDialogClose(open, nil, clear)
}
