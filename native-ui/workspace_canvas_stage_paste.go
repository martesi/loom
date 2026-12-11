package nativeui

import (
	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

type canvasEditPasteStage struct {
	center     chronolayout.Point
	worldWidth float64
}

func (w *WorkspaceData) stageEditPaste(result *nativeMediaImportResult) error {
	stage := result.editStage
	if stage == nil || len(result.ids) == 0 || w.Canvas == nil || w.Mode != string(workspaceToolbarEdit) {
		return nil
	}
	newIDs := make(map[int64]bool, len(result.ids))
	for _, id := range result.ids {
		newIDs[id] = true
	}
	linked := linkedCanvasImageIDs(w.Canvas.Relationships)
	width := workspaceCanvasLayoutWidth(w, stage.worldWidth)
	world := w.canvasWorldBoxes(w.Mode, width, workspaceCanvasGroupSpacing(w))
	obstacles := make([]chronolayout.Box, 0, len(world))
	nodes := make([]chronolayout.Node, 0, len(newIDs))
	stagedItems := make(map[string]service.ImageInfo, len(newIDs))
	for _, projected := range world {
		item, box := projected.item, projected.layout
		if newIDs[item.ID] && !item.Placed && !linked[item.ID] && !item.Missing && !item.Trashed {
			nodes = append(nodes, chronolayout.Node{ID: box.ID, Width: box.Width, Height: box.Height})
			stagedItems[box.ID] = item
		} else {
			obstacles = append(obstacles, box)
		}
	}
	staged, err := chronolayout.StageOrphans(nodes, obstacles, stage.center)
	if err != nil || len(staged) == 0 {
		return err
	}
	if w.canvasEditPoses == nil {
		w.canvasEditPoses = make(map[int64]canvasEditPose, len(staged))
	}
	for _, box := range staged {
		item := stagedItems[box.ID]
		w.canvasEditPoses[item.ID] = canvasEditPose{
			savedX: item.CanvasX, savedY: item.CanvasY,
			staged: true, position: chronolayout.Point{X: box.X, Y: box.Y},
		}
	}
	w.canvasProjection.modes[1].valid = false
	return nil
}
