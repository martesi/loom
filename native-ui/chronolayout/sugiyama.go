package chronolayout

import (
	"context"
	"errors"
	"fmt"
	"math"
)

const (
	layoutXGap = 40.0
	layoutYGap = 60.0
)

type dagPair struct {
	source string
	target string
}

type sugiNode struct {
	original  *dagNode
	edgeLabel string
	topLayer  int
	bottom    int
	layer     int
	x         float64
	y         float64
	children  []*sugiNode
	parents   []*sugiNode
}

func computeSubgraphLayout(nodes []Node, edges []Edge) (map[string]Point, map[string]float64, error) {
	return computeSubgraphLayoutContext(context.Background(), nodes, edges)
}

func computeSubgraphLayoutContext(ctx context.Context, nodes []Node, edges []Edge) (map[string]Point, map[string]float64, error) {
	positions := make(map[string]Point, len(nodes))
	layers := make(map[string]float64, len(nodes))
	if len(nodes) == 0 {
		return positions, layers, nil
	}
	sizes := make(map[string]Node, len(nodes))
	for _, node := range nodes {
		sizes[node.ID] = node
	}

	dagNodes := make([]*dagNode, 0, len(nodes))
	nodeByID := make(map[string]*dagNode, len(nodes))
	links := make([]dagPair, 0, len(edges))
	seenPairs := make(map[dagPair]bool)
	getNode := func(id string) *dagNode {
		if node := nodeByID[id]; node != nil {
			return node
		}
		size := sizes[id]
		node := &dagNode{id: id, size: size, order: len(dagNodes)}
		nodeByID[id] = node
		dagNodes = append(dagNodes, node)
		return node
	}
	for _, edge := range edges {
		if _, sourceExists := sizes[edge.Source]; !sourceExists {
			continue
		}
		if _, targetExists := sizes[edge.Target]; !targetExists {
			continue
		}
		pair := dagPair{source: edge.Source, target: edge.Target}
		if seenPairs[pair] {
			continue
		}
		seenPairs[pair] = true
		links = append(links, pair)
		source, target := getNode(edge.Source), getNode(edge.Target)
		source.outgoing = append(source.outgoing, target)
		target.incoming = append(target.incoming, source)
	}
	if len(links) == 0 {
		orphanX := 0.0
		for _, node := range nodes {
			positions[node.ID] = Point{X: orphanX}
			orphanX += node.Width + layoutXGap
		}
		return positions, layers, nil
	}

	graphLinks := make([]directedNodeLink[*dagNode], len(links))
	for i, link := range links {
		graphLinks[i] = directedNodeLink[*dagNode]{source: nodeByID[link.source], target: nodeByID[link.target]}
	}
	dagNodes = graphNodeOrder(dagNodes, graphLinks, dagChildren, dagParents)
	for index, node := range dagNodes {
		node.order = index
	}
	ordered := topologicalDAG(dagNodes)
	layerModel := lpModel{}
	variables := make(map[*dagNode]int, len(dagNodes))
	for _, node := range dagNodes {
		variables[node] = layerModel.variable(0)
	}
	for _, node := range ordered {
		for _, child := range node.outgoing {
			layerModel.constraint(map[int]float64{
				variables[child]: 1,
				variables[node]:  -1,
			}, 1)
			layerModel.objective[variables[node]]++
			layerModel.objective[variables[child]]--
		}
	}
	layerValues, err := solveLP(ctx, layerModel, true)
	if err != nil {
		return nil, nil, fmt.Errorf("assign Sugiyama layers: %w", err)
	}
	minimum := 0.0
	for _, value := range layerValues {
		minimum = math.Min(minimum, value)
	}
	maxLayer := 0
	for _, node := range dagNodes {
		value := math.Round(layerValues[variables[node]] - minimum)
		if math.Abs(value-(layerValues[variables[node]]-minimum)) > 1e-6 || value < 0 {
			return nil, nil, errors.New("Sugiyama simplex returned a non-integral layer")
		}
		node.layer = int(value)
		maxLayer = max(maxLayer, node.layer)
	}

	layerNodes, actuals, err := buildSugiLayers(dagNodes, maxLayer)
	if err != nil {
		return nil, nil, err
	}
	assignSugiLayerCoordinates(layerNodes)
	decrossSugiLayers(ctx, layerNodes)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := assignSugiCoordinates(ctx, layerNodes); err != nil {
		return nil, nil, err
	}

	minX, minY := math.Inf(1), math.Inf(1)
	coordinateScale := 1.0
	for _, node := range dagNodes {
		sugi := actuals[node]
		position := Point{
			X: sugi.y - node.size.Width/2,
			Y: sugi.x - node.size.Height/2,
		}
		positions[node.id] = position
		layers[node.id] = sugi.y
		minX, minY = math.Min(minX, position.X), math.Min(minY, position.Y)
		coordinateScale = math.Max(coordinateScale, math.Max(
			math.Max(math.Abs(position.X), math.Abs(position.Y)),
			math.Max(node.size.Width, node.size.Height),
		))
	}
	for id, position := range positions {
		position.X = snapIntegerNoise(position.X-minX, coordinateScale)
		position.Y = snapIntegerNoise(position.Y-minY, coordinateScale)
		positions[id] = position
	}
	return positions, layers, nil
}

func snapIntegerNoise(value, scale float64) float64 {
	nearest := math.Round(value)
	ulp := math.Nextafter(scale, math.Inf(1)) - scale
	if math.Abs(value-nearest) <= 2*ulp {
		return nearest
	}
	return value
}

func buildSugiLayers(nodes []*dagNode, maxLayer int) ([][]*sugiNode, map[*dagNode]*sugiNode, error) {
	allSugiNodes := make([]*sugiNode, 0)
	actuals := make(map[*dagNode]*sugiNode, len(nodes))
	for _, node := range nodes {
		sugi := &sugiNode{original: node, topLayer: node.layer, bottom: node.layer, layer: node.layer}
		actuals[node] = sugi
		allSugiNodes = append(allSugiNodes, sugi)
	}
	sugiLinks := make([]directedNodeLink[*sugiNode], 0)
	connect := func(source, target *sugiNode) {
		connectSugi(source, target)
		sugiLinks = append(sugiLinks, directedNodeLink[*sugiNode]{source: source, target: target})
	}
	for _, node := range nodes {
		for _, target := range node.outgoing {
			if target.layer <= node.layer {
				return nil, nil, fmt.Errorf("edge %s -> %s did not advance to a Sugiyama layer", node.id, target.id)
			}
			last := actuals[node]
			for layer := node.layer + 1; layer < target.layer; layer++ {
				dummy := &sugiNode{
					edgeLabel: node.id + "->" + target.id,
					topLayer:  layer, bottom: layer, layer: layer,
				}
				allSugiNodes = append(allSugiNodes, dummy)
				connect(last, dummy)
				last = dummy
			}
			connect(last, actuals[target])
		}
	}
	orderedSugi := graphNodeOrder(allSugiNodes, sugiLinks, sugiChildren, sugiParents)
	layers := make([][]*sugiNode, maxLayer+1)
	for _, node := range orderedSugi {
		if node.original != nil {
			for layer := node.topLayer; layer <= node.bottom; layer++ {
				layers[layer] = append(layers[layer], node)
			}
		} else {
			layers[node.layer] = append(layers[node.layer], node)
		}
	}
	for index, layer := range layers {
		if len(layer) == 0 {
			return nil, nil, fmt.Errorf("Sugiyama layout left layer %d empty", index)
		}
	}
	return layers, actuals, nil
}

func connectSugi(source, target *sugiNode) {
	source.children = append(source.children, target)
	target.parents = append(target.parents, source)
}

func dagChildren(node *dagNode) []*dagNode { return node.outgoing }

func dagParents(node *dagNode) []*dagNode { return node.incoming }

func sugiChildren(node *sugiNode) []*sugiNode { return uniqueSugiNeighbors(node.children) }

func sugiParents(node *sugiNode) []*sugiNode { return uniqueSugiNeighbors(node.parents) }

func assignSugiLayerCoordinates(layers [][]*sugiNode) {
	height := -layoutYGap
	for _, layer := range layers {
		height += layoutYGap
		layerHeight := -layoutYGap
		for _, node := range layer {
			if node.original != nil {
				layerHeight = math.Max(layerHeight, node.original.size.Width)
			}
		}
		center := height + layerHeight/2
		for _, node := range layer {
			node.y = center
		}
		height += layerHeight
	}
}

func uniqueSugiNeighbors(nodes []*sugiNode) []*sugiNode {
	seen := make(map[*sugiNode]bool, len(nodes))
	unique := make([]*sugiNode, 0, len(nodes))
	for _, node := range nodes {
		if !seen[node] {
			seen[node] = true
			unique = append(unique, node)
		}
	}
	return unique
}
