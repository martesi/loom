package nativeui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

type modeLayoutCalculator func(*service.LayoutSnapshot, string, float64, float64) ([]chronolayout.Box, error)

type desktopModePayload struct {
	Path         string
	Generation   uint64
	Target       string
	Mode         string
	Canvas       *service.CanvasData
	Center       service.Viewport
	CenterIntent uint64
	Boxes        []chronolayout.Box
	LayoutWidth  float64
	GroupSpacing float64
}

func (d *Desktop) canChangeCanvasModeOnUI(c *ui.Context) bool {
	if d.closed || d.loading || d.workspace == nil || d.page != canvasPage ||
		d.owner == nil || d.dispatcher == nil || d.modeCommandID != 0 || d.arrangeCommandID != 0 || d.workspace.Canvas == nil {
		return false
	}
	return validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds(c))
}

func (d *Desktop) changeCanvasModeOnUI(target string, c *ui.Context) {
	if target != string(workspaceToolbarView) && target != string(workspaceToolbarEdit) {
		return
	}
	if !d.canChangeCanvasModeOnUI(c) || normalizeCanvasMode(d.workspace.Mode) == target {
		return
	}
	bounds := d.canvasHost.Bounds(c)
	viewport := d.workspace.Viewport
	width := float64(bounds.W) / viewport.Zoom
	if !finiteCanvasValue(width) || width <= 0 {
		return
	}
	path := d.workspace.Repository.Path
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	d.cameraIntentSequence++
	intent := d.cameraIntentSequence
	session := fmt.Sprintf("%s#%d", path, generation)
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: canvasModeCommand, generation: generation, session: session,
		targetPath: path, mode: target, modeViewport: viewport,
		modeIntent: intent, modeWidth: float64(bounds.W), modeHeight: float64(bounds.H),
	})
	if !accepted {
		d.modeStatus = "Mode change failed: command queue is unavailable."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.modeCommandID = id
	d.modeCommandPath = path
	d.modeCommandGen = generation
	d.modeTarget = target
	d.modeStatus = "Switching to " + strings.ToUpper(target[:1]) + target[1:] + "…"
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeCanvasModeCommand(command repositoryCommand) (status commandStatus, resultErr error) {
	payload := &desktopModePayload{
		Path: command.targetPath, Generation: command.generation, Target: command.mode,
		CenterIntent: command.modeIntent, Center: command.modeViewport,
	}
	defer func() {
		if d.owner != nil {
			d.owner.setModeResult(command.id, payload)
		}
	}()
	if command.targetPath == "" || (command.mode != string(workspaceToolbarView) && command.mode != string(workspaceToolbarEdit)) {
		return commandFailed, errors.New("canvas mode transition is missing a valid repository or target")
	}
	if !validViewport(command.modeViewport) || !validModeHostSize(command.modeWidth, command.modeHeight) {
		return d.failModeTransition(command, payload, errors.New("canvas host bounds or viewport are invalid"))
	}
	fallbackWidth := command.modeWidth / command.modeViewport.Zoom
	settings := &service.SettingsService{}
	configuredWidth := ""
	if command.mode == string(workspaceToolbarView) {
		var err error
		configuredWidth, err = settings.Get(command.targetPath, arrangeLayoutWidthSetting)
		if err != nil {
			return d.failModeTransition(command, payload, fmt.Errorf("read canvas layout width: %w", err))
		}
	}
	width, err := resolveArrangeLayoutWidth(configuredWidth, fallbackWidth)
	if err != nil {
		return d.failModeTransition(command, payload, err)
	}
	configuredSpacing, err := settings.Get(command.targetPath, arrangeGroupSpacingSetting)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("read canvas group spacing: %w", err))
	}
	spacing := parseArrangeGroupSpacing(configuredSpacing)
	payload.LayoutWidth, payload.GroupSpacing = width, spacing
	images := &service.ImageService{}
	snapshot, err := images.GetLayoutSnapshot(command.targetPath)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("read canvas layout snapshot: %w", err))
	}
	calculate := d.modeLayoutCalculate
	if calculate == nil {
		calculate = layoutCanvasMode
	}
	boxes, err := calculate(snapshot, command.mode, width, spacing)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("build %s canvas layout: %w", command.mode, err))
	}
	expected, before, after, err := modeGeometrySnapshots(snapshot, boxes)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("build displayed canvas geometry: %w", err))
	}
	commit := d.modeCommit
	if commit == nil {
		commit = (&service.ImageService{}).SetGeometryFromDisplayAtRevision
	}
	if err := commit(command.targetPath, snapshot.Revision, expected, before, after); err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("save canvas mode geometry: %w", err))
	}
	setMode := d.modeSettingsSet
	if setMode == nil {
		setMode = settings.Set
	}
	if err := setMode(command.targetPath, canvasModeSetting, command.mode); err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("save canvas mode: %w", err))
	}
	canvas, mode, _, err := d.reloadCanvasMode(command.targetPath)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("reload workspace after canvas mode change: %w", err))
	}
	payload.Canvas, payload.Mode, payload.Boxes = canvas, mode, boxes
	centerBoxes := modeCenterBoxes(snapshot, command.mode, boxes)
	payload.Center, err = centeredViewportForBoxes(centerBoxes, command.modeViewport, command.modeWidth, command.modeHeight)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("center %s canvas mode: %w", command.mode, err))
	}
	return commandSucceeded, nil
}

func (d *Desktop) failModeTransition(command repositoryCommand, payload *desktopModePayload, cause error) (commandStatus, error) {
	canvas, mode, _, reloadErr := d.reloadCanvasMode(command.targetPath)
	if reloadErr == nil {
		payload.Canvas, payload.Mode = canvas, mode
	}
	if reloadErr != nil {
		return commandFailed, errors.Join(cause, fmt.Errorf("reload authoritative canvas mode: %w", reloadErr))
	}
	return commandFailed, cause
}

func (d *Desktop) reloadCanvasMode(path string) (*service.CanvasData, string, service.Viewport, error) {
	if d.modeReload != nil {
		canvas, mode, viewport, err := d.modeReload(path)
		if err != nil {
			return nil, "", service.Viewport{}, err
		}
		return canvas, normalizeCanvasMode(mode), viewport, nil
	}
	canvas, err := (&service.ImageService{}).LoadCanvas(path)
	if err != nil {
		return nil, "", service.Viewport{}, fmt.Errorf("load canvas: %w", err)
	}
	mode, err := (&service.SettingsService{}).Get(path, canvasModeSetting)
	if err != nil {
		return nil, "", service.Viewport{}, fmt.Errorf("load canvas mode: %w", err)
	}
	viewport, err := (&service.ImageService{}).GetViewport(path)
	if err != nil {
		return nil, "", service.Viewport{}, fmt.Errorf("load canvas camera: %w", err)
	}
	if viewport == nil || !validViewport(*viewport) {
		return canvas, normalizeCanvasMode(mode), service.Viewport{Zoom: 1}, nil
	}
	return canvas, normalizeCanvasMode(mode), *viewport, nil
}

func modeGeometrySnapshots(
	snapshot *service.LayoutSnapshot,
	boxes []chronolayout.Box,
) ([]service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate, error) {
	if snapshot == nil {
		return nil, nil, nil, errors.New("layout snapshot is empty")
	}
	byID := make(map[int64]service.LayoutImage, len(snapshot.Images))
	for _, image := range snapshot.Images {
		byID[image.ID] = image
	}
	expected := make([]service.GeometryUpdate, 0, len(boxes))
	before := make([]service.GeometryUpdate, 0, len(boxes))
	after := make([]service.GeometryUpdate, 0, len(boxes))
	for _, box := range boxes {
		id, err := strconv.ParseInt(box.ID, 10, 64)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("invalid layout image ID %q", box.ID)
		}
		image, ok := byID[id]
		if !ok || box.Width <= 0 || box.Height <= 0 || !finiteCanvasValue(box.X) || !finiteCanvasValue(box.Y) {
			return nil, nil, nil, fmt.Errorf("invalid displayed layout box %q", box.ID)
		}
		expected = append(expected, image.Geometry)
		before = append(before, completeDisplayedGeometry(image.Geometry))
		x, y, width, height := box.X, box.Y, box.Width, box.Height
		after = append(after, service.GeometryUpdate{ImageID: id, X: &x, Y: &y, W: &width, H: &height})
	}
	return expected, before, after, nil
}

func completeDisplayedGeometry(geometry service.GeometryUpdate) service.GeometryUpdate {
	x, y := 0.0, 0.0
	if geometry.X != nil && geometry.Y != nil {
		x, y = *geometry.X, *geometry.Y
	}
	width := layoutGeometryDimension(geometry.W, canvasDefaultNodeWidth)
	height := layoutGeometryDimension(geometry.H, canvasDefaultNodeHeight)
	return service.GeometryUpdate{ImageID: geometry.ImageID, X: &x, Y: &y, W: &width, H: &height}
}

func modeCenterBoxes(snapshot *service.LayoutSnapshot, mode string, boxes []chronolayout.Box) []chronolayout.Box {
	if mode != string(workspaceToolbarEdit) {
		return boxes
	}
	connected := make(map[string]bool)
	if snapshot != nil {
		for _, relationship := range snapshot.Relationships {
			connected[strconv.FormatInt(relationship.SourceImageID, 10)] = true
			connected[strconv.FormatInt(relationship.DerivedImageID, 10)] = true
		}
	}
	loose := make([]chronolayout.Box, 0, len(boxes))
	for _, box := range boxes {
		if !connected[box.ID] {
			loose = append(loose, box)
		}
	}
	if len(loose) > 0 {
		return loose
	}
	return boxes
}
