package chronolayout

import (
	"context"
	"errors"
	"fmt"
	"math"
)

// LayoutChronologicalGraph returns a deterministic chronological projection.
func LayoutChronologicalGraph(input Input) (Projection, error) {
	return LayoutChronologicalGraphContext(context.Background(), input)
}

// LayoutChronologicalGraphContext stops speculative layout when its inputs change.
func LayoutChronologicalGraphContext(ctx context.Context, input Input) (Projection, error) {
	if err := ctx.Err(); err != nil {
		return Projection{}, err
	}
	nodes, err := validateInput(input)
	if err != nil {
		return Projection{}, err
	}
	groupGap := defaultGroupGap
	if input.GroupSpacing != nil {
		groupGap = *input.GroupSpacing
	}
	if !finite(groupGap) || groupGap < 0 || groupGap > maxLayoutPosition {
		return Projection{}, errors.New("invalid group spacing")
	}
	if input.LayoutWidth != nil && (!finite(*input.LayoutWidth) || *input.LayoutWidth <= 0) {
		return Projection{}, errors.New("invalid layout width")
	}

	groups := connectedComponents(nodes, input.Edges)
	projection := Projection{Components: make([]Component, 0, len(groups)), Staged: []Box{}}
	previous := []Component(nil)
	if input.Previous != nil {
		previous = input.Previous.Components
	}
	cache := make(map[string]Component, len(previous))
	previousByNode := make(map[string]int)
	for index, component := range previous {
		cache[component.Signature] = component
		for _, box := range component.Boxes {
			previousByNode[box.ID] = index
		}
	}

	bottom, rowTop, rowHeight, rowWidth := 0.0, 0.0, 0.0, 0.0
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return Projection{}, err
		}
		signature := componentSignature(group)
		ancestors := make([]int, 0)
		seenAncestors := make(map[int]bool)
		for _, node := range group.nodes {
			if index, exists := previousByNode[node.ID]; exists && !seenAncestors[index] {
				seenAncestors[index] = true
				ancestors = append(ancestors, index)
			}
		}
		oldTop, oldLeft := math.Inf(1), math.Inf(1)
		for _, index := range ancestors {
			for _, box := range previous[index].Boxes {
				oldTop = math.Min(oldTop, box.Y)
				oldLeft = math.Min(oldLeft, box.X)
			}
		}
		if math.IsInf(oldTop, 1) {
			oldTop, oldLeft = bottom, 0
		}
		top := math.Max(bottom, oldTop)
		boxes, cached := cache[signature]
		var placed []Box
		if cached && len(boxes.Boxes) > 0 {
			minY := boxes.Boxes[0].Y
			for _, box := range boxes.Boxes[1:] {
				minY = math.Min(minY, box.Y)
			}
			placed = translateBoxes(boxes.Boxes, 0, top-minY)
		} else {
			placed, err = freshBoxes(ctx, group.nodes, group.edges, oldLeft, top)
			if err != nil {
				return Projection{}, err
			}
		}

		if input.LayoutWidth != nil {
			minX, maxX, minY, maxY := boxBounds(placed)
			componentWidth, componentHeight := maxX-minX, maxY-minY
			if rowWidth > 0 && rowWidth+componentWidth > *input.LayoutWidth {
				rowTop += rowHeight + groupGap
				rowWidth, rowHeight = 0, 0
			}
			placed = translateBoxes(placed, rowWidth-minX, rowTop-minY)
			rowWidth += componentWidth + groupGap
			rowHeight = math.Max(rowHeight, componentHeight)
			bottom = math.Max(bottom, rowTop+rowHeight+groupGap)
		} else {
			_, _, _, maxY := boxBounds(placed)
			bottom = maxY + groupGap
		}

		edgeIDs := make([]string, len(group.edges))
		for i, edge := range group.edges {
			edgeIDs[i] = edge.ID
		}
		projection.Components = append(projection.Components, Component{
			PairingOrder: group.edges[0].PairingOrder,
			EdgeIDs:      edgeIDs,
			Boxes:        placed,
			Signature:    signature,
		})
	}

	connected := make(map[string]bool)
	obstacles := make([]Box, 0)
	for _, component := range projection.Components {
		for _, box := range component.Boxes {
			connected[box.ID] = true
			obstacles = append(obstacles, box)
		}
	}
	orphans := make([]Node, 0)
	for _, node := range nodes {
		if !connected[node.ID] {
			orphans = append(orphans, node)
		}
	}
	sortNodes(orphans, func(a, b Node) int { return compareIDs(a.ID, b.ID) })
	if input.StagingCenter != nil {
		projection.Staged, err = stageOrphans(orphans, obstacles, *input.StagingCenter)
		if err != nil {
			return Projection{}, err
		}
	}
	for _, box := range append(append([]Box(nil), obstacles...), projection.Staged...) {
		if err := validateBoxRange(box); err != nil {
			return Projection{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Projection{}, err
	}
	return projection, nil
}

func freshBoxes(ctx context.Context, nodes []Node, edges []Edge, left, top float64) ([]Box, error) {
	positions, layers, err := computeSubgraphLayoutContext(ctx, nodes, edges)
	if err != nil {
		return nil, err
	}
	boxes := make([]Box, 0, len(nodes))
	for _, node := range nodes {
		position, exists := positions[node.ID]
		if !exists {
			return nil, fmt.Errorf("missing position for node: %s", node.ID)
		}
		boxes = append(boxes, Box{
			ID: node.ID, Width: node.Width, Height: node.Height,
			X: position.X + left, Y: position.Y + top,
		})
	}
	return refineChronologicalBoxesContext(ctx, boxes, edges, layers, nil), ctx.Err()
}

func boxBounds(boxes []Box) (minX, maxX, minY, maxY float64) {
	minX, minY = math.Inf(1), math.Inf(1)
	maxX, maxY = math.Inf(-1), math.Inf(-1)
	for _, box := range boxes {
		minX = math.Min(minX, box.X)
		maxX = math.Max(maxX, box.X+box.Width)
		minY = math.Min(minY, box.Y)
		maxY = math.Max(maxY, box.Y+box.Height)
	}
	return minX, maxX, minY, maxY
}
