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
	AlignedLayout          *service.LayoutSnapshot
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
	reconcileRelationship := false
	if result := slot.Outcome.Arrange; result != nil && result.RelationshipState != nil {
		if err := d.installCanvasRelationshipStateOnUI(result.RelationshipState); err != nil {
			slot.Outcome.Status = commandFailed
			slot.Outcome.Err = errors.Join(slot.Outcome.Err, err)
			reconcileRelationship = true
		}
	}
	if result := slot.Outcome.Arrange; result != nil && result.AlignedLayout != nil {
		next := *d.workspace.Canvas
		if err := joinCanvasLayout(&next, result.AlignedLayout); err != nil {
			result.ReconciliationRequired = true
			slot.Outcome.Status = commandFailed
			slot.Outcome.Err = errors.Join(slot.Outcome.Err, err)
		} else {
			d.workspace.Canvas = &next
			d.workspace.relations = buildRelationshipIndex(&next, d.workspace.Assets)
			d.bumpPaletteContextOnUI()
		}
	}
	d.completePaletteCommandOnUI(slot.ID, slot.Outcome.Status)
	if result := slot.Outcome.Arrange; result != nil && result.ReplayedWorkspace != nil {
		replayed := *result.ReplayedWorkspace
		replayed.Viewport, replayed.ViewportSaved = d.workspace.Viewport, d.workspace.ViewportSaved
		replayed.SampledCanvasLayoutWidth = d.workspace.SampledCanvasLayoutWidth
		*d.workspace = replayed
		d.reconcileSelectionAfterReload(d.workspace)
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
	if result := slot.Outcome.Arrange; reconcileRelationship || result != nil && result.ReconciliationRequired {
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
