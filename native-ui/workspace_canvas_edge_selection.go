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

func (d *Desktop) navigateCanvasEndpointOnUI(c *ui.Context, scope canvasPointerScope, endpoint int64) bool {
	bounds := d.canvasHost.Bounds(c)
	viewport := scope.viewport
	if scope.canvas == nil || !validArrangeBounds(viewport, bounds) {
		return false
	}
	width := workspaceCanvasLayoutWidth(scope.workspace, float64(bounds.W)/viewport.Zoom)
	spacing := workspaceCanvasGroupSpacing(scope.workspace)
	for _, box := range displayedCanvasBoxesForMode(scope.canvas.Images, scope.canvas.Relationships, scope.mode, viewport, width, spacing) {
		if box.item.ID != endpoint {
			continue
		}
		viewport.X = float64(bounds.W)/2 - (box.layoutBox.X+box.layoutBox.Width/2)*viewport.Zoom
		viewport.Y = float64(bounds.H)/2 - (box.layoutBox.Y+box.layoutBox.Height/2)*viewport.Zoom
		if validViewport(viewport) {
			d.selectCanvasAssetOnUI(endpoint)
			d.changeCameraOnUI(viewport)
			d.canvasHost.Focus(c)
			return true
		}
		return false
	}
	return false
}
