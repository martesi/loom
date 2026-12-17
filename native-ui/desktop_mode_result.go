package nativeui

import (
	"fmt"
	"log"
	"strings"
)

func (d *Desktop) applyModeOutcomeOnUI(slot currentCommandOutcome) {
	if slot.ID == 0 || slot.ID != d.modeCommandID {
		return
	}
	path, generation, target := d.modeCommandPath, d.modeCommandGen, d.modeTarget
	confirmedRetry := d.modeCommandRetry
	d.modeCommandID = 0
	d.modeCommandPath = ""
	d.modeCommandGen = 0
	d.modeTarget = ""
	d.modeCommandRetry = false
	if d.owner != nil {
		d.owner.AcknowledgeModeOutcome(slot.ID)
	}
	if d.closed || d.workspace == nil || d.workspace.Repository.Path != path ||
		slot.TargetPath != path || slot.Generation != generation {
		return
	}
	payload := slot.Outcome.Mode
	previousMode := normalizeCanvasMode(d.workspace.Mode)
	if payload != nil {
		if payload.Path != path || payload.Generation != generation {
			return
		}
		if payload.Canvas != nil {
			modeChanged := d.workspace.Mode != normalizeCanvasMode(payload.Mode)
			d.workspace.Canvas = payload.Canvas
			d.workspace.relations = buildRelationshipIndex(payload.Canvas, d.workspace.Assets)
			d.workspace.Mode = normalizeCanvasMode(payload.Mode)
			if modeChanged || payload.ReloadOnly || payload.GeometryCommitted {
				d.workspace.canvasEditPoses = nil
			}
			if modeChanged || payload.GeometryCommitted {
				d.workspace.restoredView = false
				d.workspace.restoredEdit = nil
			}
			d.pruneCanvasSelectionOnUI()
			if modeChanged {
				d.canvasMarquee = nil
				d.refreshPaletteContextOnUI()
			}
			if d.selectedID > 0 && !modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, d.selectedID) {
				d.selectedID = 0
				d.selectedCanvasIDs = nil
				d.previewStatus = previewViewState{Kind: previewViewIdle}
				d.clearPreviewBitmap()
			}
		}
	}
	if payload != nil && payload.Canvas != nil {
		if payload.ReloadOnly || payload.AuthoritativeReload &&
			(previousMode != normalizeCanvasMode(payload.Mode) || payload.GeometryCommitted) {
			d.workspace.CanvasLayoutWidth = payload.CanvasLayoutWidth
			d.workspace.SampledCanvasLayoutWidth = 0
		} else if !payload.ReloadOnly && payload.Mode == target && validModeLayoutWidth(payload.LayoutWidth) {
			d.workspace.CanvasLayoutWidth = payload.LayoutWidth
			d.workspace.SampledCanvasLayoutWidth = 0
		}
		if (payload.ReloadOnly || payload.AuthoritativeReload || payload.GeometryCommitted) &&
			finiteCanvasValue(payload.GroupSpacing) && payload.GroupSpacing > 0 {
			d.workspace.GroupSpacing = payload.GroupSpacing
		}
	}
	d.updateModeGeometryRetry(path, generation, target, confirmedRetry, slot.Outcome.Status, payload)
	if payload != nil && payload.ReconciliationRequired {
		d.modeReconciliationRequired = true
		d.modeStatus = "Canvas state is out of sync. Mutations are disabled; reload the canvas to reconcile."
		if payload.ReloadOnly {
			d.modeStatus = "Canvas reload failed. Editing remains disabled. Try Reload canvas again."
		}
		log.Printf("native canvas failure operation=canvas_mode_transition status=%s cause_type=%T", slot.Outcome.Status, slot.Outcome.Err)
	} else if slot.Outcome.Status == commandSucceeded && payload != nil && payload.ReloadOnly && payload.Canvas != nil {
		d.workspace.Viewport = payload.Viewport
		d.workspace.ViewportSaved = payload.ViewportSaved
		d.modeReconciliationRequired = false
		d.cameraStatus = "Camera ready."
		if payload.ViewportSaved {
			d.cameraStatus = "Camera saved."
		}
		d.clearWorkspaceActionFailureOnUI(cameraFailureTitle)
		if strings.HasPrefix(d.arrangeStatus, "Arrange failed: reload canvas after arrange:") {
			d.arrangeStatus = "Arrange complete."
		}
		if notice := d.currentWorkspaceRevealNotice(); notice.operation == arrangeReconciliationFailureScope {
			d.clearWorkspaceActionFailureOnUI(notice.title, arrangeReconciliationFailureScope)
		}
		d.modeStatus = "Canvas reloaded. Mutations are available."
	} else if slot.Outcome.Status == commandSucceeded && payload != nil && payload.Mode == target {
		d.modeReconciliationRequired = false
		d.modeStatus = fmt.Sprintf("%s mode ready.", canvasModeLabel(target))
		d.announceCanvasModeOnUI("Switched to " + canvasModeLabel(target) + " mode.")
		if payload.CenterIntent == d.cameraIntentSequence {
			d.changeCameraAtIntentOnUI(payload.Center, payload.CenterIntent, 0)
		}
	} else {
		if payload != nil && payload.ReloadOnly {
			d.modeReconciliationRequired = true
			d.modeStatus = "Canvas reload failed. Editing remains disabled. Try Reload canvas again."
		} else {
			d.modeStatus = "Mode change failed: current mode kept."
			d.reportCanvasModeFailureOnUI(target, slot.Outcome.Err)
		}
		log.Printf("native canvas failure operation=canvas_mode_transition status=%s cause_type=%T", slot.Outcome.Status, slot.Outcome.Err)
	}
	if d.dispatcher != nil {
		d.deferUIEffect(d.dispatcher.Invalidate)
	}
}

func (d *Desktop) updateModeGeometryRetry(
	path string,
	generation uint64,
	target string,
	confirmedRetry bool,
	status commandStatus,
	payload *desktopModePayload,
) {
	if payload != nil && payload.ReloadOnly {
		if !d.modeRetry.appliesTo(path, generation) {
			d.modeRetry = modeGeometryRetryState{}
			return
		}
		// Keep a confirmed partial commit while the authoritative mode is still elsewhere.
		if status == commandSucceeded && payload.Canvas != nil && payload.Mode == d.modeRetry.Target {
			d.modeRetry = modeGeometryRetryState{}
		}
		return
	}
	if status == commandSucceeded && payload != nil && payload.Canvas != nil && payload.Mode == target {
		d.modeRetry = modeGeometryRetryState{}
		return
	}
	if payload != nil && payload.GeometryCommitted {
		if payload.Canvas != nil && payload.Mode == target {
			d.modeRetry = modeGeometryRetryState{}
		} else {
			d.modeRetry = modeGeometryRetryState{
				Path: path, Generation: generation, Target: target,
			}
		}
		return
	}
	if confirmedRetry {
		if payload != nil && payload.Canvas != nil && payload.Mode == target {
			d.modeRetry = modeGeometryRetryState{}
		} else if !d.modeRetry.matches(path, generation, target) {
			d.modeRetry = modeGeometryRetryState{}
		}
		return
	}
	d.modeRetry = modeGeometryRetryState{}
}

func validModeLayoutWidth(width float64) bool {
	return finiteCanvasValue(width) && width > 0
}
