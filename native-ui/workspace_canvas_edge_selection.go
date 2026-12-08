package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func canvasRelationship(canvas *service.CanvasData, id int64) (service.RelationshipInfo, bool) {
	if canvas != nil && id > 0 {
		for _, relationship := range canvas.Relationships {
			if relationship.ID == id {
				return relationship, true
			}
		}
	}
	return service.RelationshipInfo{}, false
}

func (d *Desktop) canvasEdgeNavigationActionOnUI() func(*ui.Context, int64) {
	scope := d.canvasPointerScopeOnUI()
	id := d.selectedCanvasEdge
	edge, ok := canvasRelationship(scope.canvas, id)
	if !ok || d.arrangeCommandID != 0 || d.dispatcher == nil {
		return nil
	}
	return func(c *ui.Context, endpoint int64) {
		if scope != d.canvasPointerScopeOnUI() || d.selectedCanvasEdge != id || d.arrangeCommandID != 0 ||
			(endpoint != edge.SourceImageID && endpoint != edge.DerivedImageID) {
			return
		}
		bounds := d.canvasHost.Bounds(c)
		viewport := scope.viewport
		if !validArrangeBounds(viewport, bounds) {
			return
		}
		width := workspaceCanvasLayoutWidth(scope.workspace, float64(bounds.W)/viewport.Zoom)
		spacing := workspaceCanvasGroupSpacing(scope.workspace)
		for _, box := range displayedCanvasBoxesForMode(scope.canvas.Images, scope.canvas.Relationships, scope.mode, viewport, width, spacing) {
			if box.item.ID == endpoint {
				viewport.X = float64(bounds.W)/2 - (box.layoutBox.X+box.layoutBox.Width/2)*viewport.Zoom
				viewport.Y = float64(bounds.H)/2 - (box.layoutBox.Y+box.layoutBox.Height/2)*viewport.Zoom
				if validViewport(viewport) {
					d.selectCanvasAssetOnUI(endpoint)
					d.changeCameraOnUI(viewport)
					d.canvasHost.Focus(c)
				}
				return
			}
		}
	}
}

func renderSelectedCanvasEdge(c *ui.Context, edge service.RelationshipInfo, boxes []displayedCanvasBox, navigate func(*ui.Context, int64), edit func(canvasRelationshipEdit)) {
	var source, derived string
	for _, box := range boxes {
		switch box.item.ID {
		case edge.SourceImageID:
			source = box.item.FileName
		case edge.DerivedImageID:
			derived = box.item.FileName
		}
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, "Selected relationship").Role(ui.RoleHeading).FontWeight(650)
		ui.Text(c, "Source: "+source).FillWidth().SingleLine().Ellipsis("…")
		if ui.Button(c, "Go to source").Disabled(navigate == nil || source == "").Clicked() && navigate != nil {
			navigate(c, edge.SourceImageID)
		}
		ui.Text(c, "Derived: "+derived).FillWidth().SingleLine().Ellipsis("…")
		if ui.Button(c, "Go to derived").Disabled(navigate == nil || derived == "").Clicked() && navigate != nil {
			navigate(c, edge.DerivedImageID)
		}
		for _, operation := range []canvasRelationshipEdit{reverseCanvasRelationship, unlinkCanvasRelationship} {
			if ui.Button(c, operation.label()).Disabled(edit == nil).Clicked() && edit != nil {
				edit(operation)
			}
		}
	})
}
