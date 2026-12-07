package chronolayout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"unicode/utf16"
)

type componentInput struct {
	nodes []Node
	edges []Edge
}

func connectedComponents(nodes map[string]Node, edges []Edge) []componentInput {
	sorted := append([]Edge(nil), edges...)
	sortEdges(sorted)
	adjacency := make(map[string][]string)
	incident := make(map[string][]Edge)
	for _, edge := range sorted {
		adjacency[edge.Source] = append(adjacency[edge.Source], edge.Target)
		adjacency[edge.Target] = append(adjacency[edge.Target], edge.Source)
		incident[edge.Source] = append(incident[edge.Source], edge)
		incident[edge.Target] = append(incident[edge.Target], edge)
	}

	seen := make(map[string]bool, len(nodes))
	groups := make([]componentInput, 0)
	for _, edge := range sorted {
		if seen[edge.Source] {
			continue
		}
		queue := []string{edge.Source}
		seen[edge.Source] = true
		groupNodes := make([]Node, 0)
		groupEdgeSet := make(map[string]Edge)
		for head := 0; head < len(queue); head++ {
			id := queue[head]
			groupNodes = append(groupNodes, nodes[id])
			for _, link := range incident[id] {
				groupEdgeSet[link.ID] = link
			}
			for _, neighbor := range adjacency[id] {
				if seen[neighbor] {
					continue
				}
				seen[neighbor] = true
				queue = append(queue, neighbor)
			}
		}
		groupEdges := make([]Edge, 0, len(groupEdgeSet))
		for _, link := range groupEdgeSet {
			groupEdges = append(groupEdges, link)
		}
		sortEdges(groupEdges)
		compareNode := func(a, b Node) int {
			firstA, firstB := incident[a.ID][0], incident[b.ID][0]
			if order := compareEdges(firstA, firstB); order != 0 {
				return order
			}
			return compareIDs(a.ID, b.ID)
		}
		groups = append(groups, componentInput{
			nodes: topologicalNodes(groupNodes, groupEdges, compareNode),
			edges: groupEdges,
		})
	}
	return groups
}

func topologicalNodes(nodes []Node, edges []Edge, compareNode func(Node, Node) int) []Node {
	byID := make(map[string]Node, len(nodes))
	degree := make(map[string]int, len(nodes))
	targets := make(map[string][]string)
	for _, node := range nodes {
		byID[node.ID] = node
		degree[node.ID] = 0
	}
	for _, edge := range edges {
		degree[edge.Target]++
		targets[edge.Source] = append(targets[edge.Source], edge.Target)
	}
	ready := make([]Node, 0, len(nodes))
	for _, node := range nodes {
		if degree[node.ID] == 0 {
			ready = append(ready, node)
		}
	}
	sortNodes(ready, compareNode)
	sorted := make([]Node, 0, len(nodes))
	for len(ready) > 0 {
		node := ready[0]
		ready = ready[1:]
		sorted = append(sorted, node)
		for _, target := range targets[node.ID] {
			degree[target]--
			if degree[target] == 0 {
				ready = append(ready, byID[target])
			}
		}
		sortNodes(ready, compareNode)
	}
	return sorted
}

func compareIDs(a, b string) int {
	left, right := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(left) && i < len(right); i++ {
		if left[i] < right[i] {
			return -1
		}
		if left[i] > right[i] {
			return 1
		}
	}
	if len(left) < len(right) {
		return -1
	}
	if len(left) > len(right) {
		return 1
	}
	return 0
}

func compareEdges(a, b Edge) int {
	if a.PairingOrder < b.PairingOrder {
		return -1
	}
	if a.PairingOrder > b.PairingOrder {
		return 1
	}
	return compareIDs(a.ID, b.ID)
}

func sortEdges(edges []Edge) {
	sort.SliceStable(edges, func(i, j int) bool { return compareEdges(edges[i], edges[j]) < 0 })
}

func sortNodes(nodes []Node, compare func(Node, Node) int) {
	sort.SliceStable(nodes, func(i, j int) bool { return compare(nodes[i], nodes[j]) < 0 })
}

func componentSignature(group componentInput) (string, error) {
	rows := make([]any, 2)
	nodeRows := make([][]any, 0, len(group.nodes))
	for _, node := range group.nodes {
		nodeRows = append(nodeRows, []any{node.ID, node.Width, node.Height})
	}
	edgeRows := make([][]any, 0, len(group.edges))
	for _, edge := range group.edges {
		edgeRows = append(edgeRows, []any{edge.ID, edge.Source, edge.Target, edge.PairingOrder})
	}
	rows[0], rows[1] = nodeRows, edgeRows
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(rows); err != nil {
		return "", fmt.Errorf("encode component signature: %w", err)
	}
	return string(bytes.TrimSuffix(encoded.Bytes(), []byte{'\n'})), nil
}
