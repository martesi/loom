package chronolayout

import "math"

// ArrangeSubgraph matches Wails' Edit "Arrange Subgraph" rather than
// arranging the chronological View projection. Only selected boxes move.
func ArrangeSubgraph(selected, other []Box, edges []Edge) (map[string]Point, error) {
	if len(selected) < 2 {
		return nil, nil
	}
	nodes := make([]Node, 0, len(selected))
	ids := make(map[string]bool, len(selected))
	left, top := math.Inf(1), math.Inf(1)
	for _, box := range selected {
		if err := validateBoxRange(box); err != nil {
			return nil, err
		}
		nodes = append(nodes, Node{ID: box.ID, Width: box.Width, Height: box.Height})
		ids[box.ID] = true
		left, top = math.Min(left, box.X), math.Min(top, box.Y)
	}
	if len(other) != 0 {
		// A cluster goes below, not between, unselected cards.
		left, top = math.Inf(1), math.Inf(-1)
		for _, box := range other {
			if err := validateBoxRange(box); err != nil {
				return nil, err
			}
			left, top = math.Min(left, box.X), math.Max(top, box.Y+box.Height)
		}
		top += layoutYGap
	}
	induced := make([]Edge, 0, len(edges))
	for _, edge := range edges {
		if ids[edge.Source] && ids[edge.Target] {
			induced = append(induced, edge)
		}
	}
	if _, err := validateInput(Input{Nodes: nodes, Edges: induced}); err != nil {
		return nil, err
	}
	positions, _, err := computeSubgraphLayout(nodes, induced)
	if err != nil {
		return nil, err
	}
	connectedBottom := 0.0
	for _, box := range selected {
		if pos, linked := positions[box.ID]; linked {
			connectedBottom = math.Max(connectedBottom, pos.Y+box.Height)
		}
	}
	orphanX := 0.0
	for _, box := range selected {
		pos, linked := positions[box.ID]
		if !linked {
			// The raw Go solver lays out only the connected boxes when
			// edges exist. Wails adds selected loose cards in input order.
			pos = Point{X: orphanX, Y: connectedBottom + layoutYGap}
			orphanX += box.Width + layoutXGap
		}
		box.X, box.Y = left+pos.X, top+pos.Y
		if err := validateBoxRange(box); err != nil {
			return nil, err
		}
		positions[box.ID] = Point{X: box.X, Y: box.Y}
	}
	return positions, nil
}
