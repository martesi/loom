package nativeui

import (
	"errors"
	"log"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const arrangeReconciliationFailureScope = "canvas-layout-reconciliation"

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
	EditedGeometry         []service.GeometryUpdate
	ShelfPlacement         *canvasShelfPlacement
	GeometryCommitted      bool
	Center                 *arrangeViewCenter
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
	d.pendingCanvasMove = nil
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
			if err == nil {
				for _, changed := range result.EditedGeometry {
					delete(d.workspace.canvasEditPoses, changed.ImageID)
				}
			}
		}
		if err != nil {
			reconciliationRequired = true
			slot.Outcome.Status = commandFailed
			slot.Outcome.Err = errors.Join(slot.Outcome.Err, err)
		} else if len(placedSelection) != 0 {
			if !d.canvasDrawers.keepsAssetsOpen() {
				d.setCanvasDrawerOpenOnUI(false, false)
			}
			d.setCanvasSelectionOnUI(placedSelection)
			// Floating Assets may stay mounted without rebuilding the shell.
			d.restoreCanvasFocus = true
			if d.canvasHost.Valid() && d.canvasPointerScopeOnUI().workspace != nil {
				d.restoreCanvasFocus = false
				d.canvasHost.Focus()
			}
		}
	}
	d.completePaletteCommandOnUI(slot.ID, slot.Outcome.Status)
	if result := slot.Outcome.Arrange; result != nil && result.ReplayedWorkspace != nil {
		replayed := *result.ReplayedWorkspace
		replayed.Viewport, replayed.ViewportSaved = d.workspace.Viewport, d.workspace.ViewportSaved
		replayed.SampledCanvasLayoutWidth = d.workspace.SampledCanvasLayoutWidth
		replayed.restoredEdit = nil
		if replayed.Mode == d.workspace.Mode {
			replayed.restoredEdit = d.workspace.restoredEdit
		}
		if d.workspace.Mode != replayed.Mode {
			d.canvasMarquee = nil
		}
		d.reconcileRetainedPostersOnUI(replayed.Assets, replayed.ArchivedAssets, replayed.TrashedAssets)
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
		d.workspace.restoredView = false
		d.workspace.canvasEditPoses = nil
	}
	if result := slot.Outcome.Arrange; slot.Outcome.Status == commandUnknown || reconciliationRequired || result != nil && result.ReconciliationRequired {
		d.modeReconciliationRequired = true
		d.modeStatus = "Canvas state is out of sync. Mutations are disabled; reload the canvas to reconcile."
	}
	operation := "Arrange"
	if result := slot.Outcome.Arrange; result != nil && result.Operation != "" {
		operation = result.Operation
	}
	if slot.Outcome.Status == commandSucceeded {
		if result := slot.Outcome.Arrange; result != nil && result.GeometryCommitted && result.Canvas != nil {
			d.recenterArrangedViewOnUI(result.Center, generation)
		}
		d.arrangeStatus = operation + " complete."
		d.clearWorkspaceActionFailureOnUI(operation + " failed")
		if result := slot.Outcome.Arrange; result != nil && result.Message != "" {
			d.arrangeStatus = result.Message
		}
	} else {
		message := "operation did not complete"
		if slot.Outcome.Err != nil {
			message = slot.Outcome.Err.Error()
		}
		d.arrangeStatus = operation + " failed: " + message
		if slot.Outcome.Status != commandCanceled && slot.Outcome.Status != commandSuperseded {
			reason := "The Canvas operation did not complete. Try again."
			scope := ""
			result := slot.Outcome.Arrange
			switch {
			case result != nil && result.GeometryCommitted:
				reason = "The layout was saved, but Canvas couldn’t refresh. Reload Canvas before trying again."
				scope = arrangeReconciliationFailureScope
			case slot.Outcome.Status == commandUnknown:
				reason = "Couldn’t confirm whether the Canvas operation completed. Reload Canvas before trying again."
				scope = arrangeReconciliationFailureScope
			case reconciliationRequired || result != nil && result.ReconciliationRequired:
				reason = "Canvas couldn’t refresh. Reload Canvas before trying again."
				scope = arrangeReconciliationFailureScope
			case errors.Is(slot.Outcome.Err, service.ErrStaleCanvasLayout):
				reason = "The layout changed. Review the Canvas and try again."
			case errors.Is(slot.Outcome.Err, service.ErrCanvasRelationshipCycle):
				reason = "This relationship would create a cycle."
			}
			d.showScopedWorkspaceActionFailureOnUI(operation+" failed", reason, scope)
		}
		log.Printf("native canvas failure operation=canvas_layout action=%s status=%s cause=%v", operation, slot.Outcome.Status, slot.Outcome.Err)
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) showCanvasOperationFailureOnUI(operation, reason string) {
	title := operation + " failed"
	d.arrangeStatus = title + ": " + reason
	d.showWorkspaceActionFailureOnUI(title, reason)
}

func (d *Desktop) recenterArrangedViewOnUI(center *arrangeViewCenter, generation uint64) {
	if center == nil || center.intent != d.cameraIntentSequence || !d.isCurrent(generation) ||
		normalizeCanvasMode(d.workspace.Mode) != string(workspaceToolbarView) {
		return
	}
	w := d.workspace
	world := w.canvasWorldBoxes(w.Mode, w.CanvasLayoutWidth, workspaceCanvasGroupSpacing(w))
	boxes := make([]chronolayout.Box, 0, len(world))
	for _, box := range world {
		boxes = append(boxes, box.layout)
	}
	viewport, err := centeredViewportForBoxes(boxes, center.viewport, float64(center.bounds.W), float64(center.bounds.H))
	if err != nil {
		log.Printf("native camera failure operation=arrange_view_center cause_type=%T", err)
		return
	}
	if viewport != w.Viewport {
		d.changeCameraAtIntentOnUI(viewport, center.intent, 0)
	}
}
