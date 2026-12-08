package nativeui

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const (
	arrangeLayoutWidthSetting           = "canvas_layout_width"
	arrangeGroupSpacingSetting          = "canvas_group_spacing"
	canvasViewLayoutWidthSetting        = "canvas_view_layout_width"
	canvasProjectionGroupSpacingSetting = "canvas_projection_group_spacing"
	arrangeDefaultGroupSpacing          = 120.0
)

type arrangeGeometryCommit func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error

type arrangeInputCalculator func(
	*service.LayoutSnapshot,
	float64,
	float64,
) (chronolayout.Input, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate, error)

func (d *Desktop) canArrangeOnUI(c *ui.Context) bool {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil || d.page != canvasPage ||
		d.owner == nil || d.dispatcher == nil || d.arrangeCommandID != 0 || d.modeCommandID != 0 {
		return false
	}
	if d.workspace.Canvas == nil || d.canvasHost.Bounds(c) == (ui.Rect{}) {
		return false
	}
	return validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds(c))
}

func validArrangeBounds(viewport service.Viewport, bounds ui.Rect) bool {
	return validViewport(viewport) && finiteCanvasBound(bounds.X) && finiteCanvasBound(bounds.Y) &&
		finiteCanvasBound(bounds.W) && finiteCanvasBound(bounds.H) && bounds.W > 0 && bounds.H > 0
}

func (d *Desktop) arrangeCanvasOnUI(c *ui.Context) {
	if !d.canArrangeOnUI(c) {
		return
	}
	workspace := d.workspace
	path := workspace.Repository.Path
	viewport := workspace.Viewport
	bounds := d.canvasHost.Bounds(c)
	fallbackWidth := float64(bounds.W) / viewport.Zoom
	if !finiteCanvasValue(fallbackWidth) || fallbackWidth <= 0 {
		d.arrangeStatus = "Arrange failed: canvas width is unavailable."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	session := fmt.Sprintf("%s#%d", path, generation)
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: arrangeCommand, generation: generation, session: session,
		targetPath: path, layoutWidth: fallbackWidth,
	})
	if !accepted {
		d.arrangeStatus = "Arrange failed: command queue is unavailable."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.arrangeCommandID = id
	d.arrangeCommandPath = path
	d.arrangeCommandGen = generation
	d.arrangeStatus = "Arranging…"
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeArrangeCommand(command repositoryCommand) (status commandStatus, resultErr error) {
	payload := &desktopArrangePayload{Path: command.targetPath, Generation: command.generation}
	defer func() {
		if command.targetPath != "" {
			canvas, reloadErr := (&service.ImageService{}).LoadCanvas(command.targetPath)
			if reloadErr != nil {
				reloadErr = fmt.Errorf("reload canvas after arrange: %w", reloadErr)
				if resultErr == nil {
					resultErr = reloadErr
					status = commandFailed
				} else {
					resultErr = errors.Join(resultErr, reloadErr)
				}
			} else {
				payload.Canvas = canvas
			}
		}
		if d.owner != nil {
			d.owner.setArrangeResult(command.id, payload)
		}
	}()

	if command.targetPath == "" {
		return commandFailed, errors.New("arrange is missing its repository identity")
	}
	settings := &service.SettingsService{}
	configuredWidth, err := settings.Get(command.targetPath, arrangeLayoutWidthSetting)
	if err != nil {
		return commandFailed, fmt.Errorf("read canvas layout width: %w", err)
	}
	layoutWidth, err := resolveArrangeLayoutWidth(configuredWidth, command.layoutWidth)
	if err != nil {
		return commandFailed, err
	}
	configuredSpacing, err := settings.Get(command.targetPath, arrangeGroupSpacingSetting)
	if err != nil {
		return commandFailed, fmt.Errorf("read canvas group spacing: %w", err)
	}
	groupSpacing := parseArrangeGroupSpacing(configuredSpacing)
	payload.LayoutWidth, payload.GroupSpacing = layoutWidth, groupSpacing

	images := &service.ImageService{}
	snapshot, err := images.GetLayoutSnapshot(command.targetPath)
	if err != nil {
		return commandFailed, fmt.Errorf("read canvas layout snapshot: %w", err)
	}
	calculate := d.arrangeCalculate
	if calculate == nil {
		calculate = arrangeInput
	}
	_, expected, before, after, err := calculate(snapshot, layoutWidth, groupSpacing)
	if err != nil {
		return commandFailed, fmt.Errorf("build canvas arrangement: %w", err)
	}
	commit := d.arrangeCommit
	if commit == nil {
		commit = (&service.ImageService{}).SetGeometryFromDisplayAtRevision
	}
	if err := commit(command.targetPath, snapshot.Revision, expected, before, after); err != nil {
		return commandFailed, fmt.Errorf("save canvas arrangement: %w", err)
	}
	payload.GeometryCommitted = true
	if err := d.saveCanvasViewLayoutWidth(command.targetPath, layoutWidth); err != nil {
		return commandFailed, fmt.Errorf("save View layout width: %w", err)
	}
	if err := d.saveCanvasProjectionGroupSpacing(command.targetPath, groupSpacing); err != nil {
		return commandFailed, fmt.Errorf("save canvas projection group spacing: %w", err)
	}
	status = commandSucceeded
	return status, nil
}

func resolveArrangeLayoutWidth(configured string, fallback float64) (float64, error) {
	if value, ok := parsePositiveCanvasWidth(configured); ok {
		return value, nil
	}
	if !finiteCanvasValue(fallback) || fallback <= 0 {
		return 0, errors.New("canvas layout width and sampled canvas width are unavailable")
	}
	return fallback, nil
}

func persistCanvasViewLayoutWidth(path string, layoutWidth float64) error {
	if path == "" || !finiteCanvasValue(layoutWidth) || layoutWidth <= 0 {
		return errors.New("cannot persist an invalid View layout width")
	}
	return (&service.SettingsService{}).Set(
		path, canvasViewLayoutWidthSetting, strconv.FormatFloat(layoutWidth, 'g', -1, 64),
	)
}

func (d *Desktop) saveCanvasViewLayoutWidth(path string, layoutWidth float64) error {
	if d.viewLayoutWidthSet != nil {
		return d.viewLayoutWidthSet(path, layoutWidth)
	}
	return persistCanvasViewLayoutWidth(path, layoutWidth)
}

func persistCanvasProjectionGroupSpacing(path string, groupSpacing float64) error {
	if path == "" || !finiteCanvasValue(groupSpacing) || groupSpacing <= 0 {
		return errors.New("cannot persist invalid canvas projection group spacing")
	}
	return (&service.SettingsService{}).Set(
		path, canvasProjectionGroupSpacingSetting, strconv.FormatFloat(groupSpacing, 'g', -1, 64),
	)
}

func (d *Desktop) saveCanvasProjectionGroupSpacing(path string, groupSpacing float64) error {
	return persistCanvasProjectionGroupSpacing(path, groupSpacing)
}

func parseArrangeGroupSpacing(configured string) float64 {
	switch configured {
	case "60":
		return 60
	case "120":
		return 120
	case "180":
		return 180
	case "240":
		return 240
	default:
		return arrangeDefaultGroupSpacing
	}
}

func persistedCanvasProjectionGroupSpacing(configured, persisted string) float64 {
	switch persisted {
	case "60", "120", "180", "240":
		return parseArrangeGroupSpacing(persisted)
	default:
		return parseArrangeGroupSpacing(configured)
	}
}

func arrangeInput(
	snapshot *service.LayoutSnapshot,
	layoutWidth, groupSpacing float64,
) (chronolayout.Input, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate, error) {
	if snapshot == nil {
		return chronolayout.Input{}, nil, nil, nil, errors.New("layout snapshot is empty")
	}
	imagesByID := make(map[int64]service.LayoutImage, len(snapshot.Images))
	for _, image := range snapshot.Images {
		if image.ID <= 0 {
			return chronolayout.Input{}, nil, nil, nil, fmt.Errorf("invalid layout image ID %d", image.ID)
		}
		if _, exists := imagesByID[image.ID]; exists {
			return chronolayout.Input{}, nil, nil, nil, fmt.Errorf("duplicate layout image %d", image.ID)
		}
		imagesByID[image.ID] = image
	}
	connected := make(map[int64]struct{})
	edges := make([]chronolayout.Edge, 0, len(snapshot.Relationships))
	for _, relationship := range snapshot.Relationships {
		if _, found := imagesByID[relationship.SourceImageID]; !found {
			return chronolayout.Input{}, nil, nil, nil, fmt.Errorf("relationship %d has a missing source", relationship.ID)
		}
		if _, found := imagesByID[relationship.DerivedImageID]; !found {
			return chronolayout.Input{}, nil, nil, nil, fmt.Errorf("relationship %d has a missing target", relationship.ID)
		}
		connected[relationship.SourceImageID] = struct{}{}
		connected[relationship.DerivedImageID] = struct{}{}
		edges = append(edges, chronolayout.Edge{
			ID:           strconv.FormatInt(relationship.ID, 10),
			Source:       strconv.FormatInt(relationship.SourceImageID, 10),
			Target:       strconv.FormatInt(relationship.DerivedImageID, 10),
			PairingOrder: float64(relationship.PairingOrder),
		})
	}
	nodes := make([]chronolayout.Node, 0, len(connected))
	expected := make([]service.GeometryUpdate, 0, len(connected))
	before := make([]service.GeometryUpdate, 0, len(connected))
	for _, image := range snapshot.Images {
		if _, include := connected[image.ID]; !include {
			continue
		}
		width := layoutGeometryDimension(image.Geometry.W, canvasDefaultNodeWidth)
		height := layoutGeometryDimension(image.Geometry.H, canvasDefaultNodeHeight)
		nodes = append(nodes, chronolayout.Node{ID: strconv.FormatInt(image.ID, 10), Width: width, Height: height})
		expected = append(expected, image.Geometry)
		before = append(before, image.Geometry)
	}
	input := chronolayout.Input{Nodes: nodes, Edges: edges, LayoutWidth: &layoutWidth, GroupSpacing: &groupSpacing}
	projection, err := chronolayout.LayoutChronologicalGraph(input)
	if err != nil {
		return chronolayout.Input{}, nil, nil, nil, err
	}
	positions := make(map[string]chronolayout.Box, len(connected))
	for _, component := range projection.Components {
		for _, box := range component.Boxes {
			positions[box.ID] = box
		}
	}
	after := make([]service.GeometryUpdate, len(expected))
	copy(after, expected)
	for index := range after {
		box, found := positions[strconv.FormatInt(after[index].ImageID, 10)]
		if !found {
			return chronolayout.Input{}, nil, nil, nil, fmt.Errorf("layout omitted linked image %d", after[index].ImageID)
		}
		x, y := box.X, box.Y
		after[index].X, after[index].Y = &x, &y
	}
	return input, expected, before, after, nil
}

func layoutGeometryDimension(value *float64, fallback float64) float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value <= 0 {
		return fallback
	}
	return *value
}
