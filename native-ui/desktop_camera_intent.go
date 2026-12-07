package nativeui

import (
	"fmt"
	"log"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func (d *Desktop) changeCameraOnUI(viewport service.Viewport) {
	d.cameraIntentSequence++
	d.changeCameraAtIntentOnUI(viewport, d.cameraIntentSequence, 0)
}

func (d *Desktop) changeCameraAtIntentOnUI(viewport service.Viewport, intent, dependsOn uint64) {
	if d.workspace == nil || d.loading || d.closed {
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
	if d.closed || d.loading || d.workspace == nil || d.page != canvasPage ||
		d.owner == nil || d.dispatcher == nil || d.workspace.Canvas == nil || !validViewport(d.workspace.Viewport) ||
		!validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds(c)) {
		return false
	}
	if d.modeCommandID != 0 {
		return d.workspace.Canvas != nil && len(d.workspace.Canvas.Images) > 0
	}
	return len(displayedCanvasBoxesForMode(
		d.workspace.Canvas.Images, d.workspace.Canvas.Relationships, d.workspace.Mode, d.workspace.Viewport,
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
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: setCameraCommand, generation: generation,
		session: fmt.Sprintf("%s#%d", path, generation), targetPath: path,
		fitMode: mode, fitWidth: float64(bounds.W), fitHeight: float64(bounds.H),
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
	snapshot, err := (&service.ImageService{}).GetLayoutSnapshot(command.targetPath)
	if err != nil {
		return service.Viewport{}, fmt.Errorf("read displayed layout: %w", err)
	}
	boxes, err := displayedModeBoxes(snapshot, command.fitMode)
	if err != nil {
		return service.Viewport{}, err
	}
	return fitViewportForBoxes(boxes, command.fitWidth, command.fitHeight)
}

func displayedModeBoxes(snapshot *service.LayoutSnapshot, mode string) ([]chronolayout.Box, error) {
	if snapshot == nil {
		return nil, fmt.Errorf("layout snapshot is empty")
	}
	linked := make(map[int64]bool)
	for _, relationship := range snapshot.Relationships {
		linked[relationship.SourceImageID] = true
		linked[relationship.DerivedImageID] = true
	}
	loose := make([]chronolayout.Node, 0)
	positions := make(map[int64]chronolayout.Box, len(snapshot.Images))
	for _, image := range snapshot.Images {
		width := layoutGeometryDimension(image.Geometry.W, canvasDefaultNodeWidth)
		height := layoutGeometryDimension(image.Geometry.H, canvasDefaultNodeHeight)
		placed := image.Geometry.X != nil && image.Geometry.Y != nil
		if mode == string(workspaceToolbarView) {
			if !linked[image.ID] || !placed {
				continue
			}
		} else if mode != string(workspaceToolbarEdit) {
			return nil, fmt.Errorf("invalid Fit mode %q", mode)
		}
		box := chronolayout.Box{ID: strconv.FormatInt(image.ID, 10), Width: width, Height: height}
		if placed {
			box.X, box.Y = *image.Geometry.X, *image.Geometry.Y
		} else {
			loose = append(loose, chronolayout.Node{ID: box.ID, Width: width, Height: height})
		}
		positions[image.ID] = box
	}
	if mode == string(workspaceToolbarEdit) && len(loose) > 0 {
		origin := chronolayout.Point{}
		projection, err := chronolayout.LayoutChronologicalGraph(chronolayout.Input{Nodes: loose, StagingCenter: &origin})
		if err != nil {
			return nil, fmt.Errorf("stage loose nodes for Fit: %w", err)
		}
		for _, box := range projection.Staged {
			id, err := strconv.ParseInt(box.ID, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("invalid staged image ID %q", box.ID)
			}
			positions[id] = box
		}
	}
	boxes := make([]chronolayout.Box, 0, len(positions))
	for _, image := range snapshot.Images {
		if box, ok := positions[image.ID]; ok {
			boxes = append(boxes, box)
		}
	}
	return boxes, nil
}
