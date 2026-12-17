package nativeui

import (
	"errors"
	"fmt"
	"math"
	"sort"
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
	canvasLegacyGroupSpacingSetting     = service.CanvasLegacyGroupSpacingSetting
	canvasLegacyViewLayoutWidthSetting  = service.CanvasLegacyViewLayoutWidthSetting
	arrangeDefaultGroupSpacing          = 120.0
)

type arrangeGeometryCommit func(string, string, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate) error

type arrangeViewCenter struct {
	viewport service.Viewport
	bounds   ui.Rect
	intent   uint64
}

type arrangeInputCalculator func(
	*service.LayoutSnapshot,
	float64,
	float64,
	*chronolayout.Point,
) (chronolayout.Input, []service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate, error)

func (d *Desktop) canArrangeOnUI() bool {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil || d.page != canvasPage ||
		d.owner == nil || d.dispatcher == nil || d.arrangeCommandID != 0 || d.modeCommandID != 0 {
		return false
	}
	if d.workspace.Canvas == nil || d.canvasHost.Bounds() == (ui.Rect{}) {
		return false
	}
	return validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds())
}

func validArrangeBounds(viewport service.Viewport, bounds ui.Rect) bool {
	return validViewport(viewport) && finiteCanvasBound(bounds.X) && finiteCanvasBound(bounds.Y) &&
		finiteCanvasBound(bounds.W) && finiteCanvasBound(bounds.H) && bounds.W > 0 && bounds.H > 0
}

func (d *Desktop) arrangeCanvasOnUI() {
	if !d.canArrangeOnUI() {
		return
	}
	workspace := d.workspace
	path := workspace.Repository.Path
	viewport := workspace.Viewport
	bounds := d.canvasHost.Bounds()
	fallbackWidth := float64(bounds.W) / viewport.Zoom
	if !finiteCanvasValue(fallbackWidth) || fallbackWidth <= 0 {
		d.showCanvasOperationFailureOnUI("Arrange", "Canvas width is unavailable.")
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	var stagingCenter *chronolayout.Point
	if d.currentCanvasMode() == string(workspaceToolbarEdit) {
		stagingCenter = &chronolayout.Point{
			X: (float64(bounds.W)/2 - viewport.X) / viewport.Zoom,
			Y: (float64(bounds.H)/2 - viewport.Y) / viewport.Zoom,
		}
	}
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	session := fmt.Sprintf("%s#%d", path, generation)
	var center *arrangeViewCenter
	if normalizeCanvasMode(workspace.Mode) == string(workspaceToolbarView) {
		center = &arrangeViewCenter{viewport: viewport, bounds: bounds, intent: d.cameraIntentSequence + 1}
	}
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: arrangeCommand, generation: generation, session: session,
		targetPath: path, layoutWidth: fallbackWidth,
		stagingCenter: stagingCenter, arrangeCenter: center, canvasEditPoses: workspace.captureCanvasEditPoses(),
	})
	if !accepted {
		d.showCanvasOperationFailureOnUI("Arrange", "The command queue is unavailable. Try again.")
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	if center != nil {
		d.cameraIntentSequence = center.intent
	}
	d.arrangeCommandID = id
	d.arrangeCommandPath = path
	d.arrangeCommandGen = generation
	d.arrangeStatus = "Arranging…"
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeArrangeCommand(command repositoryCommand) (status commandStatus, resultErr error) {
	payload := &desktopArrangePayload{Path: command.targetPath, Generation: command.generation, Center: command.arrangeCenter}
	defer func() {
		if command.targetPath != "" {
			reload := d.arrangeReload
			if reload == nil {
				reload = loadCanvasWithLayout
			}
			canvas, reloadErr := reload(command.targetPath)
			if reloadErr != nil {
				payload.ReconciliationRequired = true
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
	var layoutWidth float64
	var explicitWidth bool
	if command.stagingCenter == nil {
		configuredWidth, err := settings.Get(command.targetPath, arrangeLayoutWidthSetting)
		if err != nil {
			return commandFailed, fmt.Errorf("read canvas layout width: %w", err)
		}
		_, explicitWidth = parsePositiveCanvasWidth(configuredWidth)
		layoutWidth, err = resolveArrangeLayoutWidth(configuredWidth, command.layoutWidth)
		if err != nil {
			return commandFailed, err
		}
	}
	configuredSpacing, err := settings.Get(command.targetPath, arrangeGroupSpacingSetting)
	if err != nil {
		return commandFailed, fmt.Errorf("read canvas group spacing: %w", err)
	}
	groupSpacing := parseArrangeGroupSpacing(configuredSpacing)

	images := &service.ImageService{}
	snapshot, err := images.GetLayoutSnapshot(command.targetPath)
	if err != nil {
		return commandFailed, fmt.Errorf("read canvas layout snapshot: %w", err)
	}
	calculate := d.arrangeCalculate
	if calculate == nil {
		calculate = arrangeInput
	}
	_, expected, before, after, err := calculate(snapshot, layoutWidth, groupSpacing, command.stagingCenter)
	if err != nil {
		return commandFailed, fmt.Errorf("build canvas arrangement: %w", err)
	}
	if center := command.arrangeCenter; command.stagingCenter == nil && center != nil && !explicitWidth && len(after) > 0 {
		top, bottom := math.Inf(1), math.Inf(-1)
		for _, item := range after {
			if item.Y != nil {
				top = min(top, *item.Y)
				bottom = max(bottom, *item.Y+layoutGeometryDimension(item.H, canvasDefaultNodeHeight))
			}
		}
		width := overviewPackingWidth(layoutWidth, bottom-top, float64(center.bounds.W), float64(center.bounds.H))
		if width > layoutWidth {
			layoutWidth = width
			_, expected, before, after, err = calculate(snapshot, layoutWidth, groupSpacing, command.stagingCenter)
			if err != nil {
				return commandFailed, fmt.Errorf("pack wide canvas overview: %w", err)
			}
		}
	}
	payload.LayoutWidth, payload.GroupSpacing = layoutWidth, groupSpacing
	command.canvasEditPoses.applyHistoryBefore(snapshot.Revision, before)
	if d.arrangeCommit != nil {
		if err := d.arrangeCommit(command.targetPath, snapshot.Revision, expected, before, after); err != nil {
			return commandFailed, fmt.Errorf("prepare canvas arrangement: %w", err)
		}
	}
	settingsToPersist := map[string]string{
		canvasProjectionGroupSpacingSetting: canvasProjectionGroupSpacingValue(groupSpacing),
	}
	if command.stagingCenter == nil {
		settingsToPersist[canvasViewLayoutWidthSetting] = canvasViewLayoutWidthValue(layoutWidth)
		if d.viewLayoutWidthSet != nil {
			if err := d.viewLayoutWidthSet(command.targetPath, layoutWidth); err != nil {
				return commandFailed, fmt.Errorf("prepare View layout width: %w", err)
			}
		}
	}
	if err := images.SetGeometryFromDisplayAtRevisionWithSettings(
		command.targetPath, snapshot.Revision, expected, before, after, settingsToPersist,
	); err != nil {
		return commandFailed, fmt.Errorf("save canvas arrangement and projection: %w", err)
	}
	payload.GeometryCommitted = true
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

func canvasViewLayoutWidthValue(layoutWidth float64) string {
	return strconv.FormatFloat(layoutWidth, 'g', -1, 64)
}

func canvasProjectionGroupSpacingValue(groupSpacing float64) string {
	return strconv.FormatFloat(groupSpacing, 'g', -1, 64)
}

func canvasProjectionSettingValues(layoutWidth, groupSpacing float64) map[string]string {
	return map[string]string{
		canvasViewLayoutWidthSetting:        canvasViewLayoutWidthValue(layoutWidth),
		canvasProjectionGroupSpacingSetting: canvasProjectionGroupSpacingValue(groupSpacing),
	}
}

func canvasModeProjectionSettings(mode string, layoutWidth, groupSpacing float64) map[string]string {
	settings := canvasProjectionSettingValues(layoutWidth, groupSpacing)
	settings[canvasModeSetting] = mode
	if mode != string(workspaceToolbarView) {
		delete(settings, canvasViewLayoutWidthSetting)
	}
	return settings
}

func orderedCanvasSettingKeys(settings map[string]string) []string {
	keys := make([]string, 0, len(settings))
	for key := range settings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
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

func persistedCanvasProjectionGroupSpacing(persisted string) float64 {
	if !validPersistedCanvasProjectionGroupSpacing(persisted) {
		return arrangeDefaultGroupSpacing
	}
	return parseArrangeGroupSpacing(persisted)
}

func validPersistedCanvasProjectionGroupSpacing(persisted string) bool {
	switch persisted {
	case "60", "120", "180", "240":
		return true
	default:
		return false
	}
}

func arrangeInput(
	snapshot *service.LayoutSnapshot,
	layoutWidth, groupSpacing float64,
	stagingCenter *chronolayout.Point,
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
	count := len(connected)
	if stagingCenter != nil {
		count = len(snapshot.Images)
	}
	nodes := make([]chronolayout.Node, 0, count)
	expected := make([]service.GeometryUpdate, 0, count)
	before := make([]service.GeometryUpdate, 0, count)
	for _, image := range snapshot.Images {
		if _, include := connected[image.ID]; !include && stagingCenter == nil {
			continue
		}
		width := layoutGeometryDimension(image.Geometry.W, canvasDefaultNodeWidth)
		height := layoutGeometryDimension(image.Geometry.H, canvasDefaultNodeHeight)
		nodes = append(nodes, chronolayout.Node{ID: strconv.FormatInt(image.ID, 10), Width: width, Height: height})
		expected = append(expected, image.Geometry)
		before = append(before, image.Geometry)
	}
	input := chronolayout.Input{Nodes: nodes, Edges: edges, GroupSpacing: &groupSpacing, StagingCenter: stagingCenter}
	// The Edit projection packs with its intrinsic width; View uses the sampled or configured width.
	if stagingCenter == nil {
		input.LayoutWidth = &layoutWidth
	}
	projection, err := chronolayout.LayoutChronologicalGraph(input)
	if err != nil {
		return chronolayout.Input{}, nil, nil, nil, err
	}
	positions := make(map[string]chronolayout.Box, len(nodes))
	for _, component := range projection.Components {
		for _, box := range component.Boxes {
			positions[box.ID] = box
		}
	}
	for _, box := range projection.Staged {
		positions[box.ID] = box
	}
	after := make([]service.GeometryUpdate, len(expected))
	copy(after, expected)
	for index := range after {
		box, found := positions[strconv.FormatInt(after[index].ImageID, 10)]
		if !found {
			return chronolayout.Input{}, nil, nil, nil, fmt.Errorf("layout omitted image %d", after[index].ImageID)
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
