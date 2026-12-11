package nativeui

import (
	"errors"
	"log"

	"loom/internal/service"
)

type desktopArrangePayload struct {
	Operation              string
	Message                string
	SourceWorkspace        *WorkspaceData
	ReplayedWorkspace      *WorkspaceData
	Path                   string
	Generation             uint64
	Canvas                 *service.CanvasData
	RelationshipState      *canvasRelationshipState
	GeometryLayout         *service.LayoutSnapshot
	GeometryProjection     *workspaceProjection
	ShelfPlacement         *canvasShelfPlacement
	GeometryCommitted      bool
	ReconciliationRequired bool
	LayoutWidth            float64
	GroupSpacing           float64
}

func (d *Desktop) applyArrangeOutcomeOnUI(slot currentCommandOutcome) {
	if slot.ID == 0 || slot.ID != d.arrangeCommandID {
		return
	}
	path, generation := d.arrangeCommandPath, d.arrangeCommandGen
	d.arrangeCommandID = 0
	d.arrangeCommandPath = ""
	d.arrangeCommandGen = 0
	if d.owner != nil {
		d.owner.AcknowledgeArrangeOutcome(slot.ID)
	}
	// Navigation advances the generation before its load succeeds. Keep a
	// committed Arrange result when the old workspace is still mounted; a
	// successful navigation will replace it, while a failed one must retain it.
	if d.closed || d.workspace == nil ||
		d.workspace.Repository.Path != path || slot.TargetPath != path || slot.Generation != generation {
		d.arrangeStatus = ""
		return
	}
	if result := slot.Outcome.Arrange; result != nil && result.SourceWorkspace != nil && result.SourceWorkspace != d.workspace {
		return
	}
	reconciliationRequired := false
	if result := slot.Outcome.Arrange; result != nil {
		var placedSelection []int64
		if placement := result.ShelfPlacement; placement != nil && result.GeometryLayout != nil &&
			slot.Outcome.Status == commandSucceeded && d.canvasShelfPressCurrentOnUI(placement.press) {
			placedSelection = placement.press.ids
		}
		var err error
		switch {
		case result.RelationshipState != nil:
			err = d.installCanvasRelationshipStateOnUI(result.RelationshipState)
		case result.GeometryLayout != nil:
			err = d.installCanvasGeometryOnUI(result.GeometryLayout, result.GeometryProjection)
		}
		if err != nil {
			reconciliationRequired = true
			slot.Outcome.Status = commandFailed
			slot.Outcome.Err = errors.Join(slot.Outcome.Err, err)
		} else if len(placedSelection) != 0 {
			if result.ShelfPlacement.press.source.shelf.drawer {
				if !d.canvasDrawers.assetsPinned {
					d.setCanvasDrawerOpenOnUI(nil, false, false)
				}
			} else {
				d.canvasAssetsShelf = nil
			}
			d.setCanvasSelectionOnUI(placedSelection)
			d.restoreCanvasFocus = true
		}
	}
	d.completePaletteCommandOnUI(slot.ID, slot.Outcome.Status)
	if result := slot.Outcome.Arrange; result != nil && result.ReplayedWorkspace != nil {
		replayed := *result.ReplayedWorkspace
		replayed.Viewport, replayed.ViewportSaved = d.workspace.Viewport, d.workspace.ViewportSaved
		replayed.SampledCanvasLayoutWidth = d.workspace.SampledCanvasLayoutWidth
		if d.workspace.Mode != replayed.Mode {
			d.canvasMarquee = nil
		}
		*d.workspace = replayed
		d.refreshHistoryFolderOnUI()
		d.refreshAssetCatalogOnUI()
		d.reconcileSelectionAfterReload(d.workspace)
		if inspector := d.inspector; inspector != nil && inspector.docked {
			d.runInspectorWorkOnUI(inspector, inspectorEdit{})
		}
		if d.preview != nil && d.page == assetsPage {
			d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), true, d.assetStatusVersion))
		}
		d.bumpPaletteContextOnUI()
	}
	if result := slot.Outcome.Arrange; result != nil && result.GeometryCommitted && validModeLayoutWidth(result.LayoutWidth) {
		d.workspace.CanvasLayoutWidth = result.LayoutWidth
		d.workspace.SampledCanvasLayoutWidth = 0
	}
	if result := slot.Outcome.Arrange; result != nil && result.Canvas != nil {
		d.workspace.Canvas = result.Canvas
		d.workspace.relations = buildRelationshipIndex(result.Canvas, d.workspace.Assets)
	}
	if result := slot.Outcome.Arrange; result != nil && result.GeometryCommitted {
		d.workspace.GroupSpacing = result.GroupSpacing
	}
	if result := slot.Outcome.Arrange; reconciliationRequired || result != nil && result.ReconciliationRequired {
		d.modeReconciliationRequired = true
		d.modeStatus = "Canvas state is out of sync. Mutations are disabled; reload the canvas to reconcile."
	}
	operation := "Arrange"
	if result := slot.Outcome.Arrange; result != nil && result.Operation != "" {
		operation = result.Operation
	}
	if slot.Outcome.Status == commandSucceeded {
		d.arrangeStatus = operation + " complete."
		if result := slot.Outcome.Arrange; result != nil && result.Message != "" {
			d.arrangeStatus = result.Message
		}
	} else {
		message := "operation did not complete"
		if slot.Outcome.Err != nil {
			message = slot.Outcome.Err.Error()
		}
		d.arrangeStatus = operation + " failed: " + message
		log.Printf("native canvas failure operation=canvas_layout action=%s status=%s cause_type=%T", operation, slot.Outcome.Status, slot.Outcome.Err)
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}
