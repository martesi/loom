package nativeui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const (
	canvasModeSetting       = "canvas_mode"
	modeLooseStageClearance = 120.0
	canvasMinimumZoom       = 0.05
	canvasFitPadding        = 1.2
)

func layoutCanvasMode(
	snapshot *service.LayoutSnapshot,
	mode string,
	layoutWidth, groupSpacing float64,
) ([]chronolayout.Box, error) {
	return layoutCanvasModeContext(context.Background(), snapshot, mode, layoutWidth, groupSpacing)
}

func layoutCanvasModeContext(ctx context.Context, snapshot *service.LayoutSnapshot, mode string, layoutWidth, groupSpacing float64) ([]chronolayout.Box, error) {
	if snapshot == nil {
		return nil, errors.New("canvas mode layout snapshot is empty")
	}
	if mode != string(workspaceToolbarView) && mode != string(workspaceToolbarEdit) {
		return nil, fmt.Errorf("invalid canvas mode %q", mode)
	}
	if !finiteCanvasValue(layoutWidth) || layoutWidth <= 0 {
		return nil, errors.New("invalid canvas mode layout width")
	}
	nodes := make([]chronolayout.Node, 0, len(snapshot.Images))
	images := make(map[int64]service.LayoutImage, len(snapshot.Images))
	for _, image := range snapshot.Images {
		if image.ID <= 0 {
			return nil, fmt.Errorf("invalid canvas mode image ID %d", image.ID)
		}
		if _, exists := images[image.ID]; exists {
			return nil, fmt.Errorf("duplicate canvas mode image %d", image.ID)
		}
		images[image.ID] = image
		nodes = append(nodes, chronolayout.Node{
			ID:     strconv.FormatInt(image.ID, 10),
			Width:  layoutGeometryDimension(image.Geometry.W, canvasDefaultNodeWidth),
			Height: layoutGeometryDimension(image.Geometry.H, canvasDefaultNodeHeight),
		})
	}
	connected := make(map[int64]bool)
	edges := make([]chronolayout.Edge, 0, len(snapshot.Relationships))
	for _, relationship := range snapshot.Relationships {
		if _, ok := images[relationship.SourceImageID]; !ok {
			return nil, fmt.Errorf("relationship %d has a missing source", relationship.ID)
		}
		if _, ok := images[relationship.DerivedImageID]; !ok {
			return nil, fmt.Errorf("relationship %d has a missing target", relationship.ID)
		}
		connected[relationship.SourceImageID] = true
		connected[relationship.DerivedImageID] = true
		edges = append(edges, chronolayout.Edge{
			ID:           strconv.FormatInt(relationship.ID, 10),
			Source:       strconv.FormatInt(relationship.SourceImageID, 10),
			Target:       strconv.FormatInt(relationship.DerivedImageID, 10),
			PairingOrder: float64(relationship.PairingOrder),
		})
	}
	linkedNodes := make([]chronolayout.Node, 0, len(connected))
	for _, node := range nodes {
		id, _ := strconv.ParseInt(node.ID, 10, 64)
		if connected[id] {
			linkedNodes = append(linkedNodes, node)
		}
	}
	width, gap := layoutWidth, groupSpacing
	projection, err := chronolayout.LayoutChronologicalGraphContext(ctx, chronolayout.Input{
		Nodes: linkedNodes, Edges: edges, LayoutWidth: &width, GroupSpacing: &gap,
	})
	if err != nil {
		return nil, fmt.Errorf("layout linked canvas components: %w", err)
	}
	if mode == string(workspaceToolbarView) {
		return componentBoxesInNodeOrder(nodes, projection.Components), nil
	}
	return spreadEditLayoutContext(ctx, nodes, projection, groupSpacing)
}

// spreadEditLayout stages only loose nodes at the origin before clearing the
// staged rectangle with each chronological component, matching Wails Edit.
func spreadEditLayout(
	nodes []chronolayout.Node,
	projection chronolayout.Projection,
	groupSpacing float64,
) ([]chronolayout.Box, error) {
	return spreadEditLayoutContext(context.Background(), nodes, projection, groupSpacing)
}

func spreadEditLayoutContext(ctx context.Context, nodes []chronolayout.Node, projection chronolayout.Projection, groupSpacing float64) ([]chronolayout.Box, error) {
	connected := make(map[string]bool)
	positions := make(map[string]chronolayout.Box, len(nodes))
	for _, component := range projection.Components {
		for _, box := range component.Boxes {
			connected[box.ID] = true
			positions[box.ID] = box
		}
	}
	loose := make([]chronolayout.Node, 0, len(nodes))
	for _, node := range nodes {
		if !connected[node.ID] {
			loose = append(loose, node)
		}
	}
	if len(loose) == 0 {
		return boxesInNodeOrder(nodes, positions)
	}
	origin := chronolayout.Point{}
	staged, err := chronolayout.LayoutChronologicalGraphContext(ctx, chronolayout.Input{
		Nodes: loose, Edges: nil, StagingCenter: &origin,
	})
	if err != nil {
		return nil, fmt.Errorf("stage loose canvas nodes: %w", err)
	}
	if len(staged.Staged) == 0 {
		return nil, errors.New("loose canvas staging returned no boxes")
	}
	central := layoutBoxBounds(staged.Staged)
	for _, box := range staged.Staged {
		positions[box.ID] = box
	}
	placed := make([]modeObstacle, 0, len(projection.Components))
	for index, component := range projection.Components {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(component.Boxes) == 0 {
			continue
		}
		bounds, err := validLayoutBoxBounds(component.Boxes)
		if err != nil {
			return nil, fmt.Errorf("invalid connected cluster bounds: %w", err)
		}
		angle := 2 * math.Pi * float64(index) / float64(len(projection.Components))
		directionX, directionY := math.Cos(angle), math.Sin(angle)
		width, height := bounds.right-bounds.left, bounds.bottom-bounds.top
		radius := math.Max(math.Abs(directionX)*(central.right-central.left)/2+
			math.Abs(directionY)*(central.bottom-central.top)/2+
			math.Hypot(width, height)/2+groupSpacing, groupSpacing)
		left, top, candidate, found := 0.0, 0.0, modeObstacle{}, false
		type obstacle struct {
			bounds modeObstacle
			gap    float64
		}
		obstacles := make([]obstacle, 0, len(placed)+1)
		obstacles = append(obstacles, obstacle{bounds: central, gap: modeLooseStageClearance})
		for _, previous := range placed {
			obstacles = append(obstacles, obstacle{bounds: previous, gap: groupSpacing})
		}
		for pass := 0; pass <= len(obstacles); pass++ {
			centerX := (central.left+central.right)/2 + directionX*radius
			centerY := (central.top+central.bottom)/2 + directionY*radius
			left, top = centerX-width/2, centerY-height/2
			candidate = modeObstacle{left: left, top: top, right: left + width, bottom: top + height}
			collisions := make([]obstacle, 0, len(obstacles))
			for _, obstacle := range obstacles {
				if !modeObstacleClear(candidate, obstacle.bounds, obstacle.gap) {
					collisions = append(collisions, obstacle)
				}
			}
			if len(collisions) == 0 {
				placed = append(placed, candidate)
				found = true
				break
			}
			nextRadius := radius
			for _, obstacle := range collisions {
				horizontal := modeHorizontalClearance(directionX, central.left+central.right, obstacle.bounds, width, obstacle.gap)
				vertical := modeVerticalClearance(directionY, central.top+central.bottom, obstacle.bounds, height, obstacle.gap)
				step := math.Inf(1)
				for _, clearance := range []float64{horizontal, vertical} {
					if finiteCanvasValue(clearance) && clearance > radius {
						step = math.Min(step, clearance)
					}
				}
				if math.IsInf(step, 1) {
					return nil, errors.New("unable to clear Edit cluster obstacle")
				}
				nextRadius = math.Max(nextRadius, step)
			}
			if nextRadius <= radius {
				return nil, errors.New("unable to clear Edit cluster obstacle")
			}
			radius = nextRadius + math.Max(1, math.Abs(nextRadius))*1e-12
			if !finiteCanvasValue(radius) {
				return nil, errors.New("unable to place Edit cluster")
			}
		}
		if !found {
			return nil, errors.New("unable to place Edit cluster")
		}
		for _, box := range component.Boxes {
			box.X = left + box.X - bounds.left
			box.Y = top + box.Y - bounds.top
			positions[box.ID] = box
		}
	}
	return boxesInNodeOrder(nodes, positions)
}

type modeObstacle struct{ left, top, right, bottom float64 }

func layoutBoxBounds(boxes []chronolayout.Box) modeObstacle {
	bounds := modeObstacle{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1)}
	for _, box := range boxes {
		bounds.left = math.Min(bounds.left, box.X)
		bounds.top = math.Min(bounds.top, box.Y)
		bounds.right = math.Max(bounds.right, box.X+box.Width)
		bounds.bottom = math.Max(bounds.bottom, box.Y+box.Height)
	}
	return bounds
}

func validLayoutBoxBounds(boxes []chronolayout.Box) (modeObstacle, error) {
	if len(boxes) == 0 {
		return modeObstacle{}, errors.New("empty layout component")
	}
	bounds := modeObstacle{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1)}
	for _, box := range boxes {
		if !finiteCanvasValue(box.X) || !finiteCanvasValue(box.Y) ||
			!finiteCanvasValue(box.Width) || !finiteCanvasValue(box.Height) || box.Width < 0 || box.Height < 0 {
			return modeObstacle{}, fmt.Errorf("invalid box %q", box.ID)
		}
		bounds.left = math.Min(bounds.left, box.X)
		bounds.top = math.Min(bounds.top, box.Y)
		bounds.right = math.Max(bounds.right, box.X+box.Width)
		bounds.bottom = math.Max(bounds.bottom, box.Y+box.Height)
	}
	return bounds, nil
}

func modeObstacleClear(candidate, obstacle modeObstacle, clearance float64) bool {
	return candidate.left >= obstacle.right+clearance || candidate.right+clearance <= obstacle.left ||
		candidate.top >= obstacle.bottom+clearance || candidate.bottom+clearance <= obstacle.top
}

func modeHorizontalClearance(direction, doubledCenter float64, obstacle modeObstacle, width, gap float64) float64 {
	center := doubledCenter / 2
	if direction > 1e-9 {
		return (obstacle.right + gap + width/2 - center) / direction
	}
	if direction < -1e-9 {
		return (center + width/2 + gap - obstacle.left) / -direction
	}
	return math.Inf(1)
}

func modeVerticalClearance(direction, doubledCenter float64, obstacle modeObstacle, height, gap float64) float64 {
	center := doubledCenter / 2
	if direction > 1e-9 {
		return (obstacle.bottom + gap + height/2 - center) / direction
	}
	if direction < -1e-9 {
		return (center + height/2 + gap - obstacle.top) / -direction
	}
	return math.Inf(1)
}

func componentBoxesInNodeOrder(nodes []chronolayout.Node, components []chronolayout.Component) []chronolayout.Box {
	positions := make(map[string]chronolayout.Box)
	for _, component := range components {
		for _, box := range component.Boxes {
			positions[box.ID] = box
		}
	}
	boxes := make([]chronolayout.Box, 0, len(positions))
	for _, node := range nodes {
		if box, ok := positions[node.ID]; ok {
			boxes = append(boxes, box)
		}
	}
	return boxes
}

func boxesInNodeOrder(nodes []chronolayout.Node, positions map[string]chronolayout.Box) ([]chronolayout.Box, error) {
	boxes := make([]chronolayout.Box, 0, len(nodes))
	for _, node := range nodes {
		box, ok := positions[node.ID]
		if !ok {
			return nil, fmt.Errorf("missing canvas mode position for %q", node.ID)
		}
		boxes = append(boxes, box)
	}
	return boxes, nil
}

func centeredViewportForBoxes(boxes []chronolayout.Box, viewport service.Viewport, hostWidth, hostHeight float64) (service.Viewport, error) {
	if !validViewport(viewport) || !validModeHostSize(hostWidth, hostHeight) {
		return service.Viewport{}, errors.New("invalid canvas bounds or viewport for centering")
	}
	if len(boxes) == 0 {
		return viewport, nil
	}
	bounds, err := validLayoutBoxBounds(boxes)
	if err != nil {
		return service.Viewport{}, err
	}
	centerX, centerY := (bounds.left+bounds.right)/2, (bounds.top+bounds.bottom)/2
	centered := service.Viewport{
		X:    hostWidth/2 - centerX*viewport.Zoom,
		Y:    hostHeight/2 - centerY*viewport.Zoom,
		Zoom: viewport.Zoom,
	}
	if !validViewport(centered) {
		return service.Viewport{}, errors.New("canvas centering produced an invalid viewport")
	}
	return centered, nil
}

// overviewPackingWidth leaves ordinary layouts alone. A board taller than
// the window can show at minimum zoom gets more horizontal packing room.
func overviewPackingWidth(width, height, hostWidth, hostHeight float64) float64 {
	if height*canvasMinimumZoom*canvasFitPadding <= hostHeight {
		return width
	}
	return max(width, hostWidth/(canvasMinimumZoom*canvasFitPadding))
}

func fitViewportForBoxes(boxes []chronolayout.Box, hostWidth, hostHeight float64) (service.Viewport, error) {
	if len(boxes) == 0 {
		return service.Viewport{}, errors.New("cannot fit an empty canvas mode")
	}
	if !validModeHostSize(hostWidth, hostHeight) {
		return service.Viewport{}, errors.New("invalid canvas bounds for Fit")
	}
	bounds, err := validLayoutBoxBounds(boxes)
	if err != nil {
		return service.Viewport{}, err
	}
	zoom := math.Min(hostWidth/((bounds.right-bounds.left)*canvasFitPadding), hostHeight/((bounds.bottom-bounds.top)*canvasFitPadding))
	zoom = math.Max(canvasMinimumZoom, math.Min(4, zoom))
	centerX, centerY := (bounds.left+bounds.right)/2, (bounds.top+bounds.bottom)/2
	viewport := service.Viewport{X: hostWidth/2 - centerX*zoom, Y: hostHeight/2 - centerY*zoom, Zoom: zoom}
	if !validViewport(viewport) {
		return service.Viewport{}, errors.New("Fit produced an invalid viewport")
	}
	return viewport, nil
}

func validModeHostSize(width, height float64) bool {
	return finiteCanvasValue(width) && finiteCanvasValue(height) && width > 0 && height > 0
}
