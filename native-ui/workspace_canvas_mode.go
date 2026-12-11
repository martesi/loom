package nativeui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

// World geometry is reused across camera frames. Canvas snapshots are
// immutable once installed in a workspace; edits replace the snapshot.
type canvasWorldProjection struct {
	source *service.CanvasData
	modes  [2]canvasWorldMode
}

type canvasWorldMode struct {
	width, spacing float64
	boxes          []canvasWorldBox
	valid          bool
	restoredView   bool
}

type canvasWorldBox struct {
	item   service.ImageInfo
	layout chronolayout.Box
}

func (w *WorkspaceData) canvasWorldBoxes(mode string, width, spacing float64) []canvasWorldBox {
	if w.Canvas == nil {
		w.canvasProjection = canvasWorldProjection{}
		return nil
	}
	cache := &w.canvasProjection
	if cache.source != w.Canvas {
		*cache = canvasWorldProjection{source: w.Canvas}
	}
	mode = normalizeCanvasMode(mode)
	entry := &cache.modes[0]
	if mode == string(workspaceToolbarEdit) {
		entry = &cache.modes[1]
	}
	restoredView := w.restoredView && mode == string(workspaceToolbarView)
	if !entry.valid || entry.width != width || entry.spacing != spacing || entry.restoredView != restoredView {
		snapshot := w.Canvas.Layout
		if !restoredView || snapshot == nil {
			snapshot = canvasLayoutSnapshot(w.Canvas.Images, w.Canvas.Relationships)
		}
		boxes := projectCanvasWorld(w.Canvas.Images, snapshot, mode, width, spacing, restoredView)
		if mode == string(workspaceToolbarEdit) {
			w.restoreCanvasNudges(boxes)
		}
		*entry = canvasWorldMode{
			width: width, spacing: spacing, valid: true, restoredView: restoredView, boxes: boxes,
		}
	}
	return entry.boxes
}

func (w *WorkspaceData) hasCanvasWorldBox(mode string, width, spacing float64) bool {
	if !validViewport(w.Viewport) {
		return false
	}
	for _, box := range w.canvasWorldBoxes(mode, width, spacing) {
		if _, ok := box.displayedBounds(w.Viewport); ok {
			return true
		}
	}
	return false
}

func displayedCanvasBoxesForMode(
	images []service.ImageInfo,
	relationships []service.RelationshipInfo,
	mode string,
	viewport service.Viewport,
	layoutWidth, groupSpacing float64,
) []displayedCanvasBox {
	if !validViewport(viewport) {
		return nil
	}
	snapshot := canvasLayoutSnapshot(images, relationships)
	return displayCanvasWorld(projectCanvasWorld(images, snapshot, normalizeCanvasMode(mode), layoutWidth, groupSpacing, false), viewport)
}

func projectCanvasWorld(images []service.ImageInfo, snapshot *service.LayoutSnapshot, mode string, layoutWidth, groupSpacing float64, restoredView bool) []canvasWorldBox {
	boxes, err := restoredModeBoxes(snapshot, mode, layoutWidth, groupSpacing, restoredView)
	if err != nil {
		return nil
	}
	imagesByID := make(map[int64]service.ImageInfo, len(images))
	for _, image := range images {
		imagesByID[image.ID] = image
	}
	world := make([]canvasWorldBox, 0, len(boxes))
	for _, box := range boxes {
		id, err := strconv.ParseInt(box.ID, 10, 64)
		if err != nil {
			continue
		}
		if image, found := imagesByID[id]; found {
			world = append(world, canvasWorldBox{item: image, layout: box})
		}
	}
	return world
}

func displayCanvasWorld(world []canvasWorldBox, viewport service.Viewport) []displayedCanvasBox {
	if !validViewport(viewport) || world == nil {
		return nil
	}
	displayed := make([]displayedCanvasBox, 0, len(world))
	for _, box := range world {
		if bounds, ok := box.displayedBounds(viewport); ok {
			displayed = append(displayed, displayedCanvasBox{item: box.item, layoutBox: box.layout, bounds: bounds})
		}
	}
	return displayed
}

func (box canvasWorldBox) displayedBounds(viewport service.Viewport) (ui.Rect, bool) {
	x, y := box.layout.X*viewport.Zoom+viewport.X, box.layout.Y*viewport.Zoom+viewport.Y
	w, h := box.layout.Width*viewport.Zoom, box.layout.Height*viewport.Zoom
	if !finiteCanvasValue(x) || !finiteCanvasValue(y) || !finiteCanvasValue(w) || !finiteCanvasValue(h) {
		return ui.Rect{}, false
	}
	bounds := canvasFloatRect(x, y, w, h)
	ok := finiteCanvasBound(bounds.X) && finiteCanvasBound(bounds.Y) &&
		finiteCanvasBound(bounds.W) && finiteCanvasBound(bounds.H)
	return bounds, ok
}

func canvasLayoutSnapshot(images []service.ImageInfo, relationships []service.RelationshipInfo) *service.LayoutSnapshot {
	snapshot := &service.LayoutSnapshot{
		Images:        make([]service.LayoutImage, 0, len(images)),
		Relationships: make([]service.RelationshipInfo, 0, len(relationships)),
	}
	active := make(map[int64]bool, len(images))
	for _, image := range images {
		active[image.ID] = true
		geometry := service.GeometryUpdate{ImageID: image.ID}
		width, height := image.CanvasW, image.CanvasH
		geometry.W, geometry.H = &width, &height
		if image.Placed {
			x, y := image.CanvasX, image.CanvasY
			geometry.X, geometry.Y = &x, &y
		}
		snapshot.Images = append(snapshot.Images, service.LayoutImage{ID: image.ID, Geometry: geometry})
	}
	for _, relationship := range relationships {
		if active[relationship.SourceImageID] && active[relationship.DerivedImageID] {
			snapshot.Relationships = append(snapshot.Relationships, relationship)
		}
	}
	return snapshot
}

func restoredModeBoxes(snapshot *service.LayoutSnapshot, mode string, width, spacing float64, restoredView bool) ([]chronolayout.Box, error) {
	if restoredView && mode == string(workspaceToolbarView) && snapshot != nil {
		linked := linkedCanvasImageIDs(snapshot.Relationships)
		saved := make([]chronolayout.Box, 0, len(linked))
		for _, image := range snapshot.Images {
			if !linked[image.ID] {
				continue
			}
			g := image.Geometry
			if g.X == nil || g.Y == nil || !finiteCanvasValue(*g.X) || !finiteCanvasValue(*g.Y) {
				break
			}
			saved = append(saved, chronolayout.Box{
				ID: strconv.FormatInt(image.ID, 10), X: *g.X, Y: *g.Y,
				Width:  layoutGeometryDimension(g.W, canvasDefaultNodeWidth),
				Height: layoutGeometryDimension(g.H, canvasDefaultNodeHeight),
			})
		}
		// Do not mix a partial saved layout with projected linked cards.
		if len(saved) == len(linked) {
			return saved, nil
		}
	}
	return displayedModeBoxes(snapshot, mode, width, spacing)
}

func displayedModeBoxes(snapshot *service.LayoutSnapshot, mode string, layoutWidth, groupSpacing float64) ([]chronolayout.Box, error) {
	if snapshot == nil {
		return nil, fmt.Errorf("layout snapshot is empty")
	}
	if mode == string(workspaceToolbarView) {
		return layoutCanvasMode(snapshot, mode, layoutWidth, groupSpacing)
	}
	if mode != string(workspaceToolbarEdit) {
		return nil, fmt.Errorf("invalid canvas mode %q", mode)
	}
	linked := linkedCanvasImageIDs(snapshot.Relationships)
	viewBoxes, err := layoutCanvasMode(snapshot, string(workspaceToolbarView), layoutWidth, groupSpacing)
	if err != nil {
		return nil, fmt.Errorf("project linked View nodes for Edit: %w", err)
	}
	viewByID := make(map[string]chronolayout.Box, len(viewBoxes))
	for _, box := range viewBoxes {
		viewByID[box.ID] = box
	}
	positions := make(map[string]chronolayout.Box, len(snapshot.Images))
	loose := make([]chronolayout.Node, 0)
	for _, image := range snapshot.Images {
		width := layoutGeometryDimension(image.Geometry.W, canvasDefaultNodeWidth)
		height := layoutGeometryDimension(image.Geometry.H, canvasDefaultNodeHeight)
		id := strconv.FormatInt(image.ID, 10)
		if image.Geometry.X == nil || image.Geometry.Y == nil {
			if linked[image.ID] {
				if box, ok := viewByID[id]; ok {
					positions[id] = box
					continue
				}
				return nil, fmt.Errorf("missing projected View box for linked image %d", image.ID)
			}
			loose = append(loose, chronolayout.Node{ID: id, Width: width, Height: height})
			continue
		}
		positions[id] = chronolayout.Box{ID: id, X: *image.Geometry.X, Y: *image.Geometry.Y, Width: width, Height: height}
	}
	if len(loose) > 0 {
		origin := chronolayout.Point{}
		projection, err := chronolayout.LayoutChronologicalGraph(chronolayout.Input{Nodes: loose, StagingCenter: &origin})
		if err != nil {
			return nil, fmt.Errorf("stage loose canvas nodes: %w", err)
		}
		for _, box := range projection.Staged {
			positions[box.ID] = box
		}
	}
	boxes := make([]chronolayout.Box, 0, len(snapshot.Images))
	for _, image := range snapshot.Images {
		id := strconv.FormatInt(image.ID, 10)
		box, ok := positions[id]
		if !ok {
			return nil, fmt.Errorf("missing displayed canvas box for image %d", image.ID)
		}
		boxes = append(boxes, box)
	}
	return boxes, nil
}

func workspaceCanvasLayoutWidth(data *WorkspaceData, fallback float64) float64 {
	if data == nil {
		return 0
	}
	if finiteCanvasValue(data.CanvasLayoutWidth) && data.CanvasLayoutWidth > 0 {
		return data.CanvasLayoutWidth
	}
	if finiteCanvasValue(data.SampledCanvasLayoutWidth) && data.SampledCanvasLayoutWidth > 0 {
		return data.SampledCanvasLayoutWidth
	}
	width, err := resolveArrangeLayoutWidth("", fallback)
	if err != nil {
		return 0
	}
	data.SampledCanvasLayoutWidth = width
	return width
}

func parseCanvasLayoutWidth(value string) float64 {
	width, _ := parsePositiveCanvasWidth(value)
	return width
}

func parsePositiveCanvasWidth(value string) (float64, bool) {
	width, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || !finiteCanvasValue(width) || width <= 0 {
		return 0, false
	}
	return width, true
}

func workspaceCanvasGroupSpacing(data *WorkspaceData) float64 {
	if data == nil || !finiteCanvasValue(data.GroupSpacing) || data.GroupSpacing <= 0 {
		return arrangeDefaultGroupSpacing
	}
	return data.GroupSpacing
}

func linkedCanvasImageIDs(relationships []service.RelationshipInfo) map[int64]bool {
	linked := make(map[int64]bool, len(relationships)*2)
	for _, relationship := range relationships {
		linked[relationship.SourceImageID] = true
		linked[relationship.DerivedImageID] = true
	}
	return linked
}

func canvasFloatRect(x, y, width, height float64) ui.Rect {
	return ui.Rect{X: float32(x), Y: float32(y), W: float32(width), H: float32(height)}
}

func modeCanvasContains(canvas *service.CanvasData, mode string, imageID int64) bool {
	if canvas == nil || imageID <= 0 {
		return false
	}
	linked := linkedCanvasImageIDs(canvas.Relationships)
	for _, image := range canvas.Images {
		if image.ID != imageID {
			continue
		}
		if normalizeCanvasMode(mode) == string(workspaceToolbarEdit) {
			return true
		}
		return linked[image.ID]
	}
	return false
}
