package nativeui

import (
	"slices"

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

func (d *Desktop) singleCanvasEdgeIDOnUI() int64 {
	if len(d.selectedCanvasEdges) == 1 {
		return d.selectedCanvasEdges[0]
	}
	return 0
}

func (d *Desktop) selectCanvasEdgeOnUI(id int64, extend bool) {
	var selected []int64
	if extend {
		selected = slices.Clone(d.selectedCanvasEdges)
	}
	if i := slices.Index(selected, id); i >= 0 {
		selected = slices.Delete(selected, i, i+1)
	} else {
		selected = append(selected, id)
	}
	if d.selectedID != 0 || len(d.selectedCanvasIDs) != 0 {
		d.selectCanvasAssetOnUI(0)
	}
	if !slices.Equal(d.selectedCanvasEdges, selected) {
		d.selectedCanvasEdges = selected
		d.bumpPaletteContextOnUI()
	}
}

// Match Wails Inspector: list selected relationships in persisted pairing
// order, independently of the order in which the user clicked them.
func selectedCanvasRelationships(canvas *service.CanvasData, ids []int64) []service.RelationshipInfo {
	if len(ids) == 0 {
		return nil
	}
	selected := make([]service.RelationshipInfo, 0, len(ids))
	for _, edge := range canvas.Relationships {
		if slices.Contains(ids, edge.ID) {
			selected = append(selected, edge)
		}
	}
	return selected
}

func (d *Desktop) canvasEdgeNavigationActionOnUI() func(*ui.Context, int64) {
	scope := d.canvasPointerScopeOnUI()
	id := d.singleCanvasEdgeIDOnUI()
	edge, ok := canvasRelationship(scope.canvas, id)
	if !ok || d.arrangeCommandID != 0 || d.dispatcher == nil {
		return nil
	}
	return func(c *ui.Context, endpoint int64) {
		if scope != d.canvasPointerScopeOnUI() || d.singleCanvasEdgeIDOnUI() != id || d.arrangeCommandID != 0 ||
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

func renderSelectedCanvasEdges(c *ui.Context, edges []service.RelationshipInfo, boxes []displayedCanvasBox) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Textf(c, "%d relationships", len(edges)).Role(ui.RoleHeading).FontWeight(650)
		for _, edge := range edges {
			source, derived := canvasEdgeEndpointNames(edge, boxes)
			ui.Text(c, source+" → "+derived).FillWidth().SingleLine().Ellipsis("…")
		}
	})
}

func canvasEdgeEndpointNames(edge service.RelationshipInfo, boxes []displayedCanvasBox) (source, derived string) {
	for _, box := range boxes {
		switch box.item.ID {
		case edge.SourceImageID:
			source = box.item.FileName
		case edge.DerivedImageID:
			derived = box.item.FileName
		}
	}
	return source, derived
}

func renderSelectedCanvasEdge(c *ui.Context, edge service.RelationshipInfo, boxes []displayedCanvasBox, navigate func(*ui.Context, int64), edit func(canvasRelationshipEdit)) {
	source, derived := canvasEdgeEndpointNames(edge, boxes)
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
