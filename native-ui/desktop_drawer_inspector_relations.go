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

func (d *Desktop) renderCanvasInspectorRelationships(selected int64, selectedEdges []int64) {
	data := d.workspace
	panel := ui.Column().Key("inspector-relations").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(6)).Role(ui.RoleRegion).Label("Canvas relationships")
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	confirm := ui.NewSignal(inspectorRelationScope{})
	panel.Children(func() {
		row := func(edge service.RelationshipInfo, direction string, endpoint int64, multiple bool) {
			scope := inspectorRelationScope{data, data.Canvas, d.paletteContextRevision, selected, edge}
			ui.Column().Key(edge.ID).Style(style.Width(style.Fill), style.Padding(6), style.Gap(4), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(4)).Children(func() {
				goTo := func(endpoint int64, direction string, includeName bool) {
					name, _ := relationshipEndpoint(data, endpoint)
					label := "Go to " + direction
					if includeName {
						label += " asset " + name
					}
					ui.Button("Go to " + direction).Key(endpoint).Label(label).OnClick(func() {
						d.navigateInspectorRelatedAssetOnUI(scope, endpoint)
					})
				}
				if endpoint == 0 {
					goTo(edge.SourceImageID, "source", multiple)
					goTo(edge.DerivedImageID, "derived", multiple)
				} else {
					name, _ := relationshipEndpoint(data, endpoint)
					ui.Text(name).Style(style.SingleLine(true)).TruncateMiddle()
					goTo(endpoint, direction, true)
					path, ready := d.inspectorRelatedFolderTargetOnUI(scope, endpoint)
					// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
					ui.Button("Reveal in Folders").Label("Reveal " + direction + " asset " + name + " in Folders").
						Disabled(!ready || d.assetFolderReveal != nil).OnClick(func() {
						if ready && d.assetFolderReveal == nil {
							d.startAssetFolderRevealWorkOnUI(&assetFolderReveal{
								workspace: data, owner: d.inspector, path: path, revision: d.paletteContextRevision,
								scope:    inspectorScope{path: data.Repository.Path, generation: d.generation, page: canvasPage, drawer: true, ids: []int64{endpoint}},
								relation: scope, openDrawer: true,
							})
						}
					})
				}
				label := "Remove relationship"
				if endpoint > 0 {
					name, _ := relationshipEndpoint(data, endpoint)
					label += " with " + name
				} else if multiple {
					source, _ := relationshipEndpoint(data, edge.SourceImageID)
					derived, _ := relationshipEndpoint(data, edge.DerivedImageID)
					label += " from " + source + " to " + derived
				}
				ready := d.currentInspectorRelationshipOnUI(scope) && d.canEditCanvasRelationshipsOnUI(d.canvasPointerScopeOnUI())
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				ui.Button("Remove relationship").Label(label).Disabled(!ready).OnClick(func() {
					if ready {
						confirm.Set(scope)
					}
				})
			})
		}
		if selected == 0 {
			edges := selectedCanvasRelationships(data.Canvas, selectedEdges)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(edges) == 1 {
				ui.Text("1 relationship").Role(ui.RoleHeading).Style(style.FontWeight(650))
			} else {
				ui.Textf("%d relationships", len(edges)).Role(ui.RoleHeading).Style(style.FontWeight(650))
			}
			for _, edge := range edges {
				row(edge, "", 0, len(edges) > 1)
			}
		} else {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, section := range []struct {
				title, direction string
				edges            []service.RelationshipInfo
			}{
				{"Sources", "source", data.relations.sources[selected]},
				{"Derived", "derived", data.relations.derived[selected]},
			} {
				ui.Text(section.title).Role(ui.RoleHeading).Style(style.FontWeight(650))
				if len(section.edges) == 0 {
					ui.Text("None").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				}
				for _, edge := range section.edges {
					endpoint := edge.SourceImageID
					if section.direction == "derived" {
						endpoint = edge.DerivedImageID
					}
					row(edge, section.direction, endpoint, false)
				}
			}
		}
		ui.DynamicOn(confirm.Get, func(target inspectorRelationScope) {
			d.renderInspectorRelationshipRemoval(target, func() { confirm.Set(inspectorRelationScope{}) })
		})
	})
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
		!d.assetLifecycleReadyOnUI() || d.inspector == nil || d.inspector.busy || d.inspector.confirm {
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
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
