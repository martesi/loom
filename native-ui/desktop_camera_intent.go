package nativeui

import (
	"fmt"
	"log"
	"strings"

	"loom/internal/service"
)

const (
	cameraFailureTitle  = "Camera not saved"
	cameraUnsavedSuffix = " Camera changes are also unsaved."
	cameraUnknownSuffix = " The camera save outcome is unknown. Retry a camera save before navigating."
)

func (d *Desktop) withUnsavedCameraReason(reason string) string {
	if strings.HasPrefix(d.cameraStatus, cameraFailureTitle+":") {
		if strings.Contains(d.cameraStatus, "outcome is unknown") {
			return reason + cameraUnknownSuffix
		}
		return reason + cameraUnsavedSuffix
	}
	return reason
}

func (d *Desktop) clearCameraFailureOnUI() {
	d.clearWorkspaceActionFailureOnUI(cameraFailureTitle)
	if d.revealNotice != nil {
		notice := d.revealNotice.Peek()
		if notice.generation != d.generation {
			return
		}
		if reason := strings.TrimSuffix(strings.TrimSuffix(notice.reason, cameraUnsavedSuffix), cameraUnknownSuffix); reason != notice.reason {
			notice.reason = reason
			d.revealNotice.Set(notice)
		}
	}
}

func (d *Desktop) setCameraFailureOnUI(statusReason, noticeReason string) {
	d.cameraStatus = cameraFailureTitle + ": " + statusReason
	d.showWorkspaceActionFailureOnUI(cameraFailureTitle, noticeReason)
}

func (d *Desktop) changeCameraOnUI(viewport service.Viewport) {
	if d.modeReconciliationRequired {
		d.setCameraFailureOnUI("reload the canvas before changing the camera.", "Reload the canvas before changing the camera.")
		if d.dispatcher != nil {
			d.deferUIEffect(d.dispatcher.Invalidate)
		}
		return
	}
	d.cameraIntentSequence++
	dependsOn := uint64(0)
	if d.modeCommandID != 0 {
		dependsOn = d.modeCommandID
	}
	d.changeCameraAtIntentOnUI(viewport, d.cameraIntentSequence, dependsOn)
}

func (d *Desktop) changeCameraAtIntentOnUI(viewport service.Viewport, intent, dependsOn uint64) {
	if d.workspace == nil || d.loading || d.closed || d.modeReconciliationRequired {
		return
	}
	path := d.workspace.Repository.Path
	zoomedIn := d.page == canvasPage && viewport.Zoom > d.workspace.Viewport.Zoom
	d.resetCanvasPosterPromotionOnUI(true)
	d.workspace.Viewport = viewport
	if zoomedIn {
		d.canvasDetailZoom = canvasDetailZoom{workspace: d.workspace, viewport: viewport}
	}
	d.cameraStatus = "Saving camera…"
	if d.owner != nil {
		previousID := d.cameraCommandID
		d.cameraCommandID = 0
		d.cameraCommandPath = path
		d.stateMu.Lock()
		generation := d.generation
		d.stateMu.Unlock()
		session := fmt.Sprintf("%s#%d", path, generation)
		id, accepted := d.owner.Accept(repositoryCommand{
			kind: setCameraCommand, session: session, targetPath: path, camera: viewport,
			cameraIntent: intent, dependsOn: dependsOn,
		})
		if !accepted {
			if previousID != 0 {
				d.deferUIEffect(func() { d.owner.Cancel(previousID) })
			}
			d.setCameraFailureOnUI("save queue is unavailable.", "The save queue is unavailable. Try again.")
			log.Printf("native camera failure operation=viewport_save category=queue_unavailable")
			d.deferUIEffect(d.dispatcher.Invalidate)
			return
		}
		d.cameraCommandID = id
		d.cameraCommandPath = path
		if previousID != 0 {
			d.deferUIEffect(func() { d.owner.Cancel(previousID) })
		}
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	var err error
	d.runOutsideUI(func() {
		d.operationMu.Lock()
		defer d.operationMu.Unlock()
		err = (&service.ImageService{}).SetViewport(path, viewport)
	})
	if !d.isCurrent(generation) || d.workspace == nil || d.workspace.Repository.Path != path || d.workspace.Viewport != viewport {
		return
	}
	if err != nil {
		if validViewport(viewport) {
			outcome := commandOutcome{Status: commandUnknown, Err: err}
			d.reportCameraOutcomeFailureOnUI(outcome)
		} else {
			d.setCameraFailureOnUI("invalid viewport.", "The viewport is invalid. Try moving the camera again.")
		}
		log.Printf("native camera failure operation=viewport_save cause_type=%T", err)
		return
	}
	d.cameraStatus = "Camera saved."
	d.clearCameraFailureOnUI()
}

func (d *Desktop) canNavigateCanvasCameraOnUI() bool {
	return !d.closed && !d.loading && !d.modeReconciliationRequired && d.workspace != nil &&
		d.page == canvasPage && d.owner != nil && d.dispatcher != nil && d.workspace.Canvas != nil &&
		validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds())
}

func (d *Desktop) canFitCanvasOnUI() bool {
	if !d.canNavigateCanvasCameraOnUI() {
		return false
	}
	mode := normalizeCanvasMode(d.workspace.Mode)
	if d.modeCommandID != 0 {
		mode = d.modeTarget
	}
	bounds := d.canvasHost.Bounds()
	layoutWidth := workspaceCanvasLayoutWidth(d.workspace, float64(bounds.W)/d.workspace.Viewport.Zoom)
	return d.workspace.hasCanvasWorldBox(mode, layoutWidth, workspaceCanvasGroupSpacing(d.workspace))
}

func (d *Desktop) fitCanvasOnUI() {
	if !d.canFitCanvasOnUI() {
		return
	}
	bounds := d.canvasHost.Bounds()
	mode, dependsOn := normalizeCanvasMode(d.workspace.Mode), uint64(0)
	if d.modeCommandID != 0 {
		mode, dependsOn = d.modeTarget, d.modeCommandID
	} else if d.arrangeCommandID != 0 {
		dependsOn = d.arrangeCommandID
	}
	path := d.workspace.Repository.Path
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	d.cameraIntentSequence++
	intent := d.cameraIntentSequence
	previousID := d.cameraCommandID
	d.cameraCommandID = 0
	d.cameraCommandPath = path
	d.cameraStatus = "Fitting canvas…"
	fallbackWidth := float64(bounds.W) / d.workspace.Viewport.Zoom
	layoutWidth := workspaceCanvasLayoutWidth(d.workspace, fallbackWidth)
	groupSpacing := workspaceCanvasGroupSpacing(d.workspace)
	var restore restoredCanvasPose
	var nudges canvasEditPoseSnapshot
	if dependsOn == 0 {
		restore = d.workspace.restoredCanvasPoseForMode(mode)
		nudges = d.workspace.captureCanvasEditPoses()
	}
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: setCameraCommand, generation: generation,
		session: fmt.Sprintf("%s#%d", path, generation), targetPath: path,
		fitMode: mode, fitWidth: float64(bounds.W), fitHeight: float64(bounds.H),
		fitLayoutWidth: layoutWidth, fitGroupSpacing: groupSpacing,
		fitRestoredMode: restore,
		cameraIntent:    intent, dependsOn: dependsOn, canvasEditPoses: nudges,
	})
	if !accepted {
		if previousID != 0 {
			d.deferUIEffect(func() { d.owner.Cancel(previousID) })
		}
		d.setCameraFailureOnUI("fit queue is unavailable.", "The Fit queue is unavailable. Try again.")
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.cameraCommandID = id
	d.cameraCommandPath = path
	if previousID != 0 {
		d.deferUIEffect(func() { d.owner.Cancel(previousID) })
	}
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) fitCameraForCommand(command repositoryCommand) (service.Viewport, error) {
	if command.fitMode != string(workspaceToolbarView) && command.fitMode != string(workspaceToolbarEdit) {
		return service.Viewport{}, fmt.Errorf("invalid Fit mode %q", command.fitMode)
	}
	layoutWidth, groupSpacing := command.fitLayoutWidth, command.fitGroupSpacing
	if command.dependsOn != 0 {
		if d.owner == nil {
			return service.Viewport{}, fmt.Errorf("Fit dependency %d has no command owner", command.dependsOn)
		}
		dependency, ok := d.owner.Outcome(command.dependsOn)
		if !ok || dependency.Status != commandSucceeded {
			return service.Viewport{}, fmt.Errorf("Fit dependency %d did not succeed", command.dependsOn)
		}
		switch {
		case dependency.Mode != nil && !dependency.Mode.ReloadOnly && dependency.Mode.Canvas != nil &&
			dependency.Mode.Target == command.fitMode && dependency.Mode.Mode == command.fitMode:
			if !validModeLayoutWidth(dependency.Mode.LayoutWidth) {
				return service.Viewport{}, fmt.Errorf("Fit dependency %d has an invalid canvas mode width", command.dependsOn)
			}
			layoutWidth, groupSpacing = dependency.Mode.LayoutWidth, dependency.Mode.GroupSpacing
		case dependency.Arrange != nil && dependency.Arrange.GeometryCommitted && dependency.Arrange.Canvas != nil:
			view := command.fitMode == string(workspaceToolbarView)
			if !validModeLayoutWidth(dependency.Arrange.GroupSpacing) || (view && !validModeLayoutWidth(dependency.Arrange.LayoutWidth)) {
				return service.Viewport{}, fmt.Errorf("Fit dependency %d has invalid arranged layout settings", command.dependsOn)
			}
			if view {
				layoutWidth = dependency.Arrange.LayoutWidth
			}
			groupSpacing = dependency.Arrange.GroupSpacing
		default:
			return service.Viewport{}, fmt.Errorf("Fit dependency %d did not complete the requested canvas mode or arrangement", command.dependsOn)
		}
	}
	if !validModeLayoutWidth(layoutWidth) {
		return service.Viewport{}, fmt.Errorf("Fit has an invalid displayed canvas layout width")
	}
	snapshot, err := (&service.ImageService{}).GetLayoutSnapshot(command.targetPath)
	if err != nil {
		return service.Viewport{}, fmt.Errorf("read displayed layout: %w", err)
	}
	boxes, err := restoredModeBoxes(snapshot, command.fitMode, layoutWidth, groupSpacing, command.fitRestoredMode)
	if err != nil {
		return service.Viewport{}, err
	}
	command.canvasEditPoses.applyFit(snapshot.Revision, boxes)
	return fitViewportForBoxes(boxes, command.fitWidth, command.fitHeight)
}

func (d *Desktop) pendingCameraCommandID(path string) uint64 {
	if d.cameraCommandID == 0 || path == "" || d.cameraCommandPath != path {
		return 0
	}
	switch d.cameraStatus {
	case "Saving camera…", "Fitting canvas…":
		return d.cameraCommandID
	default:
		return 0
	}
}
