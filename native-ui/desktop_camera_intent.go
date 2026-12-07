package nativeui

import (
	"fmt"
	"log"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) changeCameraOnUI(viewport service.Viewport) {
	if d.modeReconciliationRequired {
		d.cameraStatus = "Camera not saved: reload the canvas before changing the camera."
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
	d.workspace.Viewport = viewport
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
			d.cameraStatus = "Camera not saved: save queue is unavailable."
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
			d.cameraStatus = cameraNotSavedMessage(commandOutcome{Status: commandUnknown, Err: err})
		} else {
			d.cameraStatus = "Camera not saved: invalid viewport."
		}
		log.Printf("native camera failure operation=viewport_save cause_type=%T", err)
		return
	}
	d.cameraStatus = "Camera saved."
}

func (d *Desktop) canFitCanvasOnUI(c *ui.Context) bool {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil || d.page != canvasPage ||
		d.owner == nil || d.dispatcher == nil || d.workspace.Canvas == nil || !validViewport(d.workspace.Viewport) ||
		!validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds(c)) {
		return false
	}
	mode := normalizeCanvasMode(d.workspace.Mode)
	if d.modeCommandID != 0 {
		mode = d.modeTarget
	}
	bounds := d.canvasHost.Bounds(c)
	layoutWidth := workspaceCanvasLayoutWidth(d.workspace, float64(bounds.W)/d.workspace.Viewport.Zoom)
	return len(displayedCanvasBoxesForMode(
		d.workspace.Canvas.Images, d.workspace.Canvas.Relationships, mode, d.workspace.Viewport,
		layoutWidth, workspaceCanvasGroupSpacing(d.workspace),
	)) > 0
}

func (d *Desktop) fitCanvasOnUI(c *ui.Context) {
	if !d.canFitCanvasOnUI(c) {
		return
	}
	bounds := d.canvasHost.Bounds(c)
	mode, dependsOn := normalizeCanvasMode(d.workspace.Mode), uint64(0)
	if d.modeCommandID != 0 {
		mode, dependsOn = d.modeTarget, d.modeCommandID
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
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: setCameraCommand, generation: generation,
		session: fmt.Sprintf("%s#%d", path, generation), targetPath: path,
		fitMode: mode, fitWidth: float64(bounds.W), fitHeight: float64(bounds.H),
		fitLayoutWidth: layoutWidth, fitGroupSpacing: groupSpacing,
		cameraIntent: intent, dependsOn: dependsOn,
	})
	if !accepted {
		if previousID != 0 {
			d.deferUIEffect(func() { d.owner.Cancel(previousID) })
		}
		d.cameraStatus = "Camera not saved: fit queue is unavailable."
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
		if !ok || dependency.Status != commandSucceeded || dependency.Mode == nil || dependency.Mode.ReloadOnly ||
			dependency.Mode.Canvas == nil || dependency.Mode.Target != command.fitMode || dependency.Mode.Mode != command.fitMode {
			return service.Viewport{}, fmt.Errorf("Fit dependency %d did not complete the requested canvas mode", command.dependsOn)
		}
		if !validModeLayoutWidth(dependency.Mode.LayoutWidth) {
			return service.Viewport{}, fmt.Errorf("Fit dependency %d has an invalid canvas layout width", command.dependsOn)
		}
		layoutWidth, groupSpacing = dependency.Mode.LayoutWidth, dependency.Mode.GroupSpacing
	}
	snapshot, err := (&service.ImageService{}).GetLayoutSnapshot(command.targetPath)
	if err != nil {
		return service.Viewport{}, fmt.Errorf("read displayed layout: %w", err)
	}
	boxes, err := displayedModeBoxes(snapshot, command.fitMode, layoutWidth, groupSpacing)
	if err != nil {
		return service.Viewport{}, err
	}
	return fitViewportForBoxes(boxes, command.fitWidth, command.fitHeight)
}
