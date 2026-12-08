package chronolayout

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

func validateInput(input Input) (map[string]Node, error) {
	nodes := make(map[string]Node, len(input.Nodes))
	budget := 0.0
	for _, node := range input.Nodes {
		if !utf8.ValidString(node.ID) {
			return nil, errors.New("node ID is not valid UTF-8")
		}
		if _, exists := nodes[node.ID]; exists {
			return nil, fmt.Errorf("duplicate node id: %s", node.ID)
		}
		if !finite(node.Width) || !finite(node.Height) || node.Width <= 0 || node.Height <= 0 {
			return nil, fmt.Errorf("invalid size for node: %s", node.ID)
		}
		budget += node.Width + node.Height + 2*gridGap
		if budget > maxLayoutPosition {
			return nil, errors.New("node dimensions exceed supported layout range")
		}
		nodes[node.ID] = node
	}
	if input.Previous != nil {
		for _, component := range input.Previous.Components {
			for _, box := range component.Boxes {
				if err := validateBoxRange(box); err != nil {
					return nil, err
				}
			}
		}
	}

	edgeIDs := make(map[string]struct{}, len(input.Edges))
	indegree := make(map[string]int, len(nodes))
	outgoing := make(map[string][]string, len(nodes))
	for id := range nodes {
		indegree[id] = 0
	}
	for _, edge := range input.Edges {
		if !utf8.ValidString(edge.ID) {
			return nil, errors.New("edge ID is not valid UTF-8")
		}
		if !utf8.ValidString(edge.Source) || !utf8.ValidString(edge.Target) {
			return nil, fmt.Errorf("endpoint ID for edge %q is not valid UTF-8", edge.ID)
		}
		if _, exists := edgeIDs[edge.ID]; exists {
			return nil, fmt.Errorf("duplicate edge id: %s", edge.ID)
		}
		if _, exists := nodes[edge.Source]; !exists {
			return nil, fmt.Errorf("missing endpoint for edge: %s", edge.ID)
		}
		if _, exists := nodes[edge.Target]; !exists {
			return nil, fmt.Errorf("missing endpoint for edge: %s", edge.ID)
		}
		if !finite(edge.PairingOrder) {
			return nil, fmt.Errorf("invalid pairing order for edge: %s", edge.ID)
		}
		edgeIDs[edge.ID] = struct{}{}
		indegree[edge.Target]++
		outgoing[edge.Source] = append(outgoing[edge.Source], edge.Target)
	}
	queue := make([]string, 0, len(nodes))
	for _, node := range input.Nodes {
		if indegree[node.ID] == 0 {
			queue = append(queue, node.ID)
		}
	}
	for head := 0; head < len(queue); head++ {
		for _, target := range outgoing[queue[head]] {
			indegree[target]--
			if indegree[target] == 0 {
				queue = append(queue, target)
			}
		}
	}
	if len(queue) != len(nodes) {
		return nil, errors.New("relationships contain a cycle")
	}
	if input.StagingCenter != nil {
		center := input.StagingCenter
		if !finite(center.X) || !finite(center.Y) {
			return nil, errors.New("invalid staging center")
		}
		if math.Abs(center.X) > maxLayoutPosition || math.Abs(center.Y) > maxLayoutPosition {
			return nil, errors.New("staging center exceeds supported layout range")
		}
	}
	return nodes, nil
}

func validateBoxRange(box Box) error {
	if !utf8.ValidString(box.ID) {
		return errors.New("box ID is not valid UTF-8")
	}
	if !finite(box.X) || !finite(box.Y) || !finite(box.Width) || !finite(box.Height) ||
		box.Width <= 0 || box.Height <= 0 ||
		math.Abs(box.X) > maxLayoutPosition || math.Abs(box.Y) > maxLayoutPosition ||
		math.Abs(box.X+box.Width) > maxLayoutPosition || math.Abs(box.Y+box.Height) > maxLayoutPosition ||
		box.X+box.Width <= box.X || box.Y+box.Height <= box.Y {
		return fmt.Errorf("box exceeds supported layout range: %s", box.ID)
	}
	return nil
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
