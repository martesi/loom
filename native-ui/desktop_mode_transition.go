package nativeui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

type modeLayoutCalculator func(*service.LayoutSnapshot, string, float64, float64) ([]chronolayout.Box, error)

type desktopModePayload struct {
	Path                   string
	Generation             uint64
	Target                 string
	Mode                   string
	GeometryCommitted      bool
	Canvas                 *service.CanvasData
	CanvasLayoutWidth      float64
	Center                 service.Viewport
	CenterIntent           uint64
	Boxes                  []chronolayout.Box
	LayoutWidth            float64
	GroupSpacing           float64
	Viewport               service.Viewport
	ViewportSaved          bool
	ReloadOnly             bool
	AuthoritativeReload    bool
	ReconciliationRequired bool
}

type modeGeometryRetryState struct {
	Path       string
	Generation uint64
	Target     string
}

func (state modeGeometryRetryState) matches(path string, generation uint64, target string) bool {
	return state.appliesTo(path, generation) && state.Target == target
}

func (state modeGeometryRetryState) appliesTo(path string, generation uint64) bool {
	return state.Path == path && state.Generation == generation &&
		(state.Target == string(workspaceToolbarView) || state.Target == string(workspaceToolbarEdit))
}

func (d *Desktop) canChangeCanvasModeOnUI() bool {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil || d.page != canvasPage ||
		d.owner == nil || d.dispatcher == nil || d.modeCommandID != 0 || d.arrangeCommandID != 0 || d.workspace.Canvas == nil {
		return false
	}
	return validArrangeBounds(d.workspace.Viewport, d.canvasHost.Bounds())
}

func (d *Desktop) changeCanvasModeOnUI(target string) {
	if target != string(workspaceToolbarView) && target != string(workspaceToolbarEdit) {
		return
	}
	if !d.canChangeCanvasModeOnUI() || normalizeCanvasMode(d.workspace.Mode) == target {
		return
	}
	bounds := d.canvasHost.Bounds()
	viewport := d.workspace.Viewport
	fallbackWidth := float64(bounds.W) / viewport.Zoom
	if !finiteCanvasValue(fallbackWidth) || fallbackWidth <= 0 {
		return
	}
	path := d.workspace.Repository.Path
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	d.cameraIntentSequence++
	intent := d.cameraIntentSequence
	sourceMode := normalizeCanvasMode(d.workspace.Mode)
	sourceWidth := workspaceCanvasLayoutWidth(d.workspace, fallbackWidth)
	sourceSpacing := d.workspace.GroupSpacing
	if !finiteCanvasValue(sourceSpacing) || sourceSpacing <= 0 {
		sourceSpacing = arrangeDefaultGroupSpacing
	}
	retry := d.modeRetry.matches(path, generation, target)
	session := fmt.Sprintf("%s#%d", path, generation)
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: canvasModeCommand, generation: generation, session: session,
		targetPath: path, mode: target, modeSource: sourceMode, modeSourceWidth: sourceWidth,
		modeSourceSpacing: sourceSpacing, modeRetry: retry, modeRestoredMode: d.workspace.restoredCanvasPoseForMode(sourceMode),
		modeLayoutWidth: fallbackWidth, modeViewport: viewport,
		modeIntent: intent, modeWidth: float64(bounds.W), modeHeight: float64(bounds.H),
		canvasEditPoses: d.workspace.captureCanvasEditPoses(),
	})
	if !accepted {
		d.modeStatus = "Mode change failed: command queue is unavailable."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	if target == string(workspaceToolbarView) {
		d.canvasConnect = canvasConnectState{}
		d.canvasLinkFocusRequest = noCanvasLinkFocus
	}
	d.modeCommandID = id
	d.modeCommandPath = path
	d.modeCommandGen = generation
	d.modeTarget = target
	d.modeCommandRetry = retry
	if !retry {
		d.modeRetry = modeGeometryRetryState{}
	}
	d.modeStatus = "Switching to " + strings.ToUpper(target[:1]) + target[1:] + "…"
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) canReloadCanvasModeOnUI() bool {
	return d.modeReconciliationRequired && !d.closed && !d.loading && d.workspace != nil &&
		d.owner != nil && d.dispatcher != nil && d.modeCommandID == 0 && d.arrangeCommandID == 0
}

func (d *Desktop) reloadCanvasModeOnUI() {
	if !d.canReloadCanvasModeOnUI() {
		return
	}
	path := d.workspace.Repository.Path
	d.stateMu.Lock()
	generation := d.generation
	d.stateMu.Unlock()
	id, accepted := d.owner.Accept(repositoryCommand{
		kind: canvasModeCommand, generation: generation, session: fmt.Sprintf("%s#%d", path, generation),
		targetPath: path, modeReloadOnly: true, modeSourceSpacing: d.workspace.GroupSpacing,
	})
	if !accepted {
		d.modeStatus = "Canvas reconciliation failed: command queue is unavailable. Mutations remain disabled."
		d.deferUIEffect(d.dispatcher.Invalidate)
		return
	}
	d.modeCommandID = id
	d.modeCommandPath = path
	d.modeCommandGen = generation
	d.modeTarget = normalizeCanvasMode(d.workspace.Mode)
	d.modeCommandRetry = false
	d.modeStatus = "Reloading authoritative canvas…"
	d.deferUIEffect(d.dispatcher.Invalidate)
}

func (d *Desktop) executeCanvasModeCommand(command repositoryCommand) (status commandStatus, resultErr error) {
	payload := &desktopModePayload{
		Path: command.targetPath, Generation: command.generation, Target: command.mode, ReloadOnly: command.modeReloadOnly,
		CenterIntent: command.modeIntent, Center: command.modeViewport,
	}
	defer func() {
		if d.owner != nil {
			d.owner.setModeResult(command.id, payload)
		}
	}()
	if command.modeReloadOnly {
		if command.targetPath == "" {
			payload.ReconciliationRequired = true
			return commandFailed, errors.New("authoritative canvas reload is missing its repository identity")
		}
		canvas, mode, viewport, saved, canvasLayoutWidth, groupSpacing, err := d.reloadCanvasMode(
			command.targetPath, command.modeSourceSpacing,
		)
		if err != nil {
			payload.ReconciliationRequired = true
			return commandFailed, fmt.Errorf("reload authoritative canvas mode: %w", err)
		}
		payload.Canvas, payload.Mode, payload.Viewport, payload.ViewportSaved = canvas, mode, viewport, saved
		payload.CanvasLayoutWidth = canvasLayoutWidth
		payload.GroupSpacing = groupSpacing
		payload.AuthoritativeReload = true
		return commandSucceeded, nil
	}
	if command.targetPath == "" || (command.mode != string(workspaceToolbarView) && command.mode != string(workspaceToolbarEdit)) {
		return commandFailed, errors.New("canvas mode transition is missing a valid repository or target")
	}
	if !validViewport(command.modeViewport) || !validModeHostSize(command.modeWidth, command.modeHeight) {
		return d.failModeTransition(command, payload, errors.New("canvas host bounds or viewport are invalid"))
	}
	fallbackWidth := command.modeLayoutWidth
	settings := &service.SettingsService{}
	configuredWidth := ""
	var err error
	if command.mode == string(workspaceToolbarView) {
		configuredWidth, err = settings.Get(command.targetPath, arrangeLayoutWidthSetting)
		if err != nil {
			return d.failModeTransition(command, payload, fmt.Errorf("read canvas layout width: %w", err))
		}
	}
	width, err := resolveModeLayoutWidth(command.mode, configuredWidth, fallbackWidth)
	if err != nil {
		return d.failModeTransition(command, payload, err)
	}
	sourceWidth := command.modeSourceWidth
	if !finiteCanvasValue(sourceWidth) || sourceWidth <= 0 {
		return d.failModeTransition(command, payload, errors.New("invalid source canvas layout width"))
	}
	sourceSpacing := command.modeSourceSpacing
	if !finiteCanvasValue(sourceSpacing) || sourceSpacing <= 0 {
		return d.failModeTransition(command, payload, errors.New("invalid source canvas group spacing"))
	}
	configuredSpacing, err := settings.Get(command.targetPath, arrangeGroupSpacingSetting)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("read canvas group spacing: %w", err))
	}
	spacing := parseArrangeGroupSpacing(configuredSpacing)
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
	// When the normal automatic packing is too tall to fit at minimum
	// zoom, pack across the window at that scale. Keep explicit widths
	// and ordinary boards unchanged.
	if _, explicit := parsePositiveCanvasWidth(configuredWidth); command.mode == string(workspaceToolbarView) && !explicit && len(boxes) > 0 {
		bounds, boundsErr := validLayoutBoxBounds(boxes)
		if boundsErr != nil {
			return d.failModeTransition(command, payload, fmt.Errorf("measure canvas overview: %w", boundsErr))
		}
		overviewWidth := command.modeWidth / (canvasMinimumZoom * canvasFitPadding)
		overviewHeight := command.modeHeight / (canvasMinimumZoom * canvasFitPadding)
		if overviewWidth > width && bounds.bottom-bounds.top > overviewHeight {
			width = overviewWidth
			boxes, err = calculate(snapshot, command.mode, width, spacing)
			if err != nil {
				return d.failModeTransition(command, payload, fmt.Errorf("pack wide canvas overview: %w", err))
			}
		}
	}
	payload.LayoutWidth, payload.GroupSpacing = width, spacing
	expected, before, after, err := modeGeometrySnapshots(
		snapshot, command.modeSource, command.mode, boxes, sourceWidth, sourceSpacing, command.modeRestoredMode, command.modeRetry,
	)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("build displayed canvas geometry: %w", err))
	}
	command.canvasEditPoses.applyHistoryBefore(snapshot.Revision, before)
	if d.modeCommit != nil {
		if err := d.modeCommit(command.targetPath, snapshot.Revision, expected, before, after); err != nil {
			return d.failModeTransition(command, payload, fmt.Errorf("prepare canvas mode commit: %w", err))
		}
	}
	settingsToPersist := canvasModeProjectionSettings(command.mode, width, spacing)
	if d.modeSettingsSet != nil {
		for _, key := range orderedCanvasSettingKeys(settingsToPersist) {
			if err := d.modeSettingsSet(command.targetPath, key, settingsToPersist[key]); err != nil {
				return d.failModeTransition(command, payload, fmt.Errorf("prepare canvas setting %q: %w", key, err))
			}
		}
	}
	if err := images.SetGeometryFromDisplayAtRevisionWithSettings(
		command.targetPath, snapshot.Revision, expected, before, after, settingsToPersist,
	); err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("save canvas mode and projection: %w", err))
	}
	payload.GeometryCommitted = true
	canvas, mode, viewport, viewportSaved, canvasLayoutWidth, groupSpacing, err := d.reloadCanvasMode(
		command.targetPath, command.modeSourceSpacing,
	)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("reload workspace after canvas mode change: %w", err))
	}
	payload.Canvas, payload.Mode, payload.Boxes = canvas, mode, boxes
	payload.CanvasLayoutWidth, payload.GroupSpacing = canvasLayoutWidth, groupSpacing
	payload.Viewport, payload.ViewportSaved = viewport, viewportSaved
	payload.AuthoritativeReload = true
	centerBoxes := modeCenterBoxes(snapshot, command.mode, boxes)
	payload.Center, err = centeredViewportForBoxes(centerBoxes, command.modeViewport, command.modeWidth, command.modeHeight)
	if err != nil {
		return d.failModeTransition(command, payload, fmt.Errorf("center %s canvas mode: %w", command.mode, err))
	}
	return commandSucceeded, nil
}

func (d *Desktop) failModeTransition(command repositoryCommand, payload *desktopModePayload, cause error) (commandStatus, error) {
	canvas, mode, viewport, viewportSaved, canvasLayoutWidth, groupSpacing, reloadErr := d.reloadCanvasMode(
		command.targetPath, command.modeSourceSpacing,
	)
	if reloadErr == nil {
		payload.Canvas, payload.Mode = canvas, mode
		payload.Viewport, payload.ViewportSaved = viewport, viewportSaved
		payload.CanvasLayoutWidth, payload.GroupSpacing = canvasLayoutWidth, groupSpacing
		payload.AuthoritativeReload = true
	}
	if reloadErr != nil {
		payload.ReconciliationRequired = true
		return commandFailed, errors.Join(cause, fmt.Errorf("reload authoritative canvas mode: %w", reloadErr))
	}
	return commandFailed, cause
}

func (d *Desktop) reloadCanvasMode(
	path string,
	fallbackGroupSpacing float64,
) (*service.CanvasData, string, service.Viewport, bool, float64, float64, error) {
	var canvas *service.CanvasData
	var mode string
	var viewport service.Viewport
	var saved bool
	if d.modeReload != nil {
		var err error
		canvas, mode, viewport, saved, err = d.modeReload(path)
		if err != nil {
			return nil, "", service.Viewport{}, false, 0, 0, err
		}
		if !validViewport(viewport) {
			viewport, saved = service.Viewport{Zoom: 1}, false
		}
	} else {
		var err error
		canvas, err = loadCanvasWithLayout(path)
		if err != nil {
			return nil, "", service.Viewport{}, false, 0, 0, fmt.Errorf("load canvas: %w", err)
		}
		mode, err = (&service.SettingsService{}).Get(path, canvasModeSetting)
		if err != nil {
			return nil, "", service.Viewport{}, false, 0, 0, fmt.Errorf("load canvas mode: %w", err)
		}
		viewportValue, err := (&service.ImageService{}).GetViewport(path)
		if err != nil {
			return nil, "", service.Viewport{}, false, 0, 0, fmt.Errorf("load canvas camera: %w", err)
		}
		saved = viewportValue != nil && validViewport(*viewportValue)
		if saved {
			viewport = *viewportValue
		} else {
			viewport = service.Viewport{Zoom: 1}
		}
	}
	_, canvasLayoutWidth, err := loadWorkspaceCanvasLayoutWidth(path, mode, (&service.SettingsService{}).Get)
	if err != nil {
		return nil, "", service.Viewport{}, false, 0, 0, fmt.Errorf("load canvas layout width: %w", err)
	}
	projectionSpacing, err := (&service.SettingsService{}).Get(path, canvasProjectionGroupSpacingSetting)
	if err != nil {
		return nil, "", service.Viewport{}, false, 0, 0, fmt.Errorf("load canvas projection group spacing: %w", err)
	}
	groupSpacing := fallbackGroupSpacing
	if validPersistedCanvasProjectionGroupSpacing(projectionSpacing) {
		groupSpacing = persistedCanvasProjectionGroupSpacing(projectionSpacing)
	} else {
		legacySpacing, err := (&service.SettingsService{}).Get(path, canvasLegacyGroupSpacingSetting)
		if err != nil {
			return nil, "", service.Viewport{}, false, 0, 0, fmt.Errorf("load legacy canvas group spacing: %w", err)
		}
		if legacySpacing != "" {
			groupSpacing = parseArrangeGroupSpacing(legacySpacing)
		}
	}
	if !finiteCanvasValue(groupSpacing) || groupSpacing <= 0 {
		groupSpacing = arrangeDefaultGroupSpacing
	}
	return canvas, normalizeCanvasMode(mode), viewport, saved, canvasLayoutWidth, groupSpacing, nil
}

func modeGeometrySnapshots(
	snapshot *service.LayoutSnapshot,
	sourceMode string,
	targetMode string,
	boxes []chronolayout.Box,
	sourceLayoutWidth, sourceGroupSpacing float64,
	restoredMode restoredCanvasPose, confirmedRetry bool,
) ([]service.GeometryUpdate, []service.GeometryUpdate, []service.GeometryUpdate, error) {
	if snapshot == nil {
		return nil, nil, nil, errors.New("layout snapshot is empty")
	}
	byID := make(map[int64]service.LayoutImage, len(snapshot.Images))
	for _, image := range snapshot.Images {
		byID[image.ID] = image
	}
	previousBoxes, err := restoredModeBoxes(snapshot, sourceMode, sourceLayoutWidth, sourceGroupSpacing, restoredMode)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("derive previous %s canvas display: %w", sourceMode, err)
	}
	previousByID := make(map[string]chronolayout.Box, len(previousBoxes))
	for _, previous := range previousBoxes {
		previousByID[previous.ID] = previous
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
		beforeGeometry := service.GeometryUpdate{}
		if displayed, ok := previousByID[box.ID]; ok {
			beforeGeometry = displayedGeometryUpdate(id, displayed)
		} else if sourceMode == string(workspaceToolbarView) && targetMode == string(workspaceToolbarEdit) {
			beforeGeometry = image.Geometry
		} else {
			return nil, nil, nil, fmt.Errorf("missing previous displayed geometry for image %d", id)
		}
		x, y, width, height := box.X, box.Y, box.Width, box.Height
		afterGeometry := service.GeometryUpdate{ImageID: id, X: &x, Y: &y, W: &width, H: &height}
		if confirmedRetry && sameModeGeometry(image.Geometry, afterGeometry) {
			// Suppress duplicate history only after the UI confirms that an earlier
			// attempt committed this target layout but failed later in the transition.
			beforeGeometry = afterGeometry
		}
		before = append(before, beforeGeometry)
		after = append(after, afterGeometry)
	}
	return expected, before, after, nil
}

func resolveModeLayoutWidth(mode, configured string, fallback float64) (float64, error) {
	switch mode {
	case string(workspaceToolbarView):
		return resolveArrangeLayoutWidth(configured, fallback)
	case string(workspaceToolbarEdit):
		return resolveArrangeLayoutWidth("", fallback)
	default:
		return 0, fmt.Errorf("invalid canvas mode target %q", mode)
	}
}

func displayedGeometryUpdate(imageID int64, box chronolayout.Box) service.GeometryUpdate {
	x, y, width, height := box.X, box.Y, box.Width, box.Height
	return service.GeometryUpdate{ImageID: imageID, X: &x, Y: &y, W: &width, H: &height}
}

func sameModeGeometry(a, b service.GeometryUpdate) bool {
	equal := func(left, right *float64) bool {
		return left == nil && right == nil || left != nil && right != nil && *left == *right
	}
	return a.ImageID == b.ImageID && equal(a.X, b.X) && equal(a.Y, b.Y) && equal(a.W, b.W) && equal(a.H, b.H)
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
