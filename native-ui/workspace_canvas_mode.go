package nativeui

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func displayedCanvasBoxesForMode(
	images []service.ImageInfo,
	relationships []service.RelationshipInfo,
	mode string,
	viewport service.Viewport,
) []displayedCanvasBox {
	if !validViewport(viewport) {
		return nil
	}
	linked := linkedCanvasImageIDs(relationships)
	staged := make(map[int64]chronolayout.Box)
	if normalizeCanvasMode(mode) == string(workspaceToolbarEdit) {
		loose := make([]chronolayout.Node, 0, len(images))
		for _, image := range images {
			if image.Placed {
				continue
			}
			width, height := displayedCanvasSize(image)
			loose = append(loose, chronolayout.Node{ID: strconv.FormatInt(image.ID, 10), Width: width, Height: height})
		}
		if len(loose) > 0 {
			origin := chronolayout.Point{}
			projection, err := chronolayout.LayoutChronologicalGraph(chronolayout.Input{Nodes: loose, StagingCenter: &origin})
			if err == nil {
				for _, box := range projection.Staged {
					id, err := strconv.ParseInt(box.ID, 10, 64)
					if err == nil {
						staged[id] = box
					}
				}
			}
		}
	}
	boxes := make([]displayedCanvasBox, 0, len(images))
	for _, image := range images {
		if normalizeCanvasMode(mode) == string(workspaceToolbarView) && (!linked[image.ID] || !image.Placed) {
			continue
		}
		if !image.Placed && normalizeCanvasMode(mode) != string(workspaceToolbarEdit) {
			continue
		}
		width, height := displayedCanvasSize(image)
		box := chronolayout.Box{
			ID: strconv.FormatInt(image.ID, 10), Width: width, Height: height,
			X: image.CanvasX, Y: image.CanvasY,
		}
		if !image.Placed {
			if positioned, ok := staged[image.ID]; ok {
				box = positioned
			}
		}
		x, y := box.X*viewport.Zoom+viewport.X, box.Y*viewport.Zoom+viewport.Y
		w, h := box.Width*viewport.Zoom, box.Height*viewport.Zoom
		if !finiteCanvasValue(x) || !finiteCanvasValue(y) || !finiteCanvasValue(w) || !finiteCanvasValue(h) {
			continue
		}
		bounds := canvasFloatRect(x, y, w, h)
		if !finiteCanvasBound(bounds.X) || !finiteCanvasBound(bounds.Y) ||
			!finiteCanvasBound(bounds.W) || !finiteCanvasBound(bounds.H) {
			continue
		}
		boxes = append(boxes, displayedCanvasBox{item: image, layoutBox: box, bounds: bounds})
	}
	return boxes
}

func linkedCanvasImageIDs(relationships []service.RelationshipInfo) map[int64]bool {
	linked := make(map[int64]bool, len(relationships)*2)
	for _, relationship := range relationships {
		linked[relationship.SourceImageID] = true
		linked[relationship.DerivedImageID] = true
	}
	return linked
}

func placedLooseCanvasCount(images []service.ImageInfo, relationships []service.RelationshipInfo) int {
	linked := linkedCanvasImageIDs(relationships)
	count := 0
	for _, image := range images {
		if image.Placed && !linked[image.ID] {
			count++
		}
	}
	return count
}

func canvasFloatRect(x, y, width, height float64) ui.Rect {
	return ui.Rect{X: float32(x), Y: float32(y), W: float32(width), H: float32(height)}
}

func modeCanvasContains(canvas *service.CanvasData, mode string, imageID int64) bool {
	if canvas == nil || imageID <= 0 {
		return false
	}
	linked := linkedCanvasImageIDs(canvas.Relationships)
	for _, image := range canvas.Images {
		if image.ID != imageID {
			continue
		}
		if normalizeCanvasMode(mode) == string(workspaceToolbarEdit) {
			return true
		}
		return image.Placed && linked[image.ID]
	}
	return false
}
