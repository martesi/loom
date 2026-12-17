package chronolayout

import (
	"context"
	"errors"
	"fmt"
	"math"
)

func assignSugiCoordinates(ctx context.Context, layers [][]*sugiNode) error {
	indices := make(map[*sugiNode]int)
	nodes := make([]*sugiNode, 0)
	for _, layer := range layers {
		for _, node := range layer {
			if _, exists := indices[node]; exists {
				continue
			}
			indices[node] = len(nodes)
			nodes = append(nodes, node)
		}
	}
	if len(nodes) == 0 {
		return nil
	}

	model := lpModel{}
	variables := make(map[*sugiNode]int, len(nodes))
	for _, node := range nodes {
		variables[node] = model.variable(0)
	}
	for _, layer := range layers {
		for i := 0; i+1 < len(layer); i++ {
			left, right := layer[i], layer[i+1]
			model.constraint(map[int]float64{
				variables[right]: 1,
				variables[left]:  -1,
			}, (nodeLength(left)+nodeLength(right))/2+layoutXGap)
		}
	}

	heightNorm, edgeCount := 0.0, 0
	for _, node := range nodes {
		for _, child := range uniqueSugiNeighbors(node.children) {
			heightNorm += child.y - node.y
			edgeCount++
		}
	}
	if edgeCount == 0 || heightNorm <= 0 {
		return errors.New("Sugiyama coordinate graph has no forward edges")
	}
	heightNorm /= float64(edgeCount)
	minPrimaryCoefficient := math.Inf(1)
	numChild, numParent := 0, 0
	for _, node := range nodes {
		children := uniqueSugiNeighbors(node.children)
		parents := uniqueSugiNeighbors(node.parents)
		if len(children) > 0 {
			numChild++
		}
		if len(parents) > 0 {
			numParent++
		}
		for _, child := range children {
			weight := 8.0
			roles := 0
			if node.original != nil {
				roles++
			}
			if child.original != nil {
				roles++
			}
			if roles == 1 {
				weight = 2
			} else if roles == 2 {
				weight = 1
			}
			height := (child.y - node.y) / heightNorm
			if height <= 0 {
				return errors.New("Sugiyama edge does not advance in layout space")
			}
			coefficient := weight / height
			minPrimaryCoefficient = math.Min(minPrimaryCoefficient, coefficient)
			slack := model.variable(coefficient)
			model.constraint(map[int]float64{
				variables[node]:  1,
				variables[child]: -1,
				slack:            1,
			}, 0)
			model.constraint(map[int]float64{
				variables[node]:  -1,
				variables[child]: 1,
				slack:            1,
			}, 0)
		}
	}
	if math.IsInf(minPrimaryCoefficient, 1) {
		return errors.New("Sugiyama coordinate graph has no weighted edges")
	}
	childEpsilon := minPrimaryCoefficient / float64(numChild+1)
	parentEpsilon := minPrimaryCoefficient / float64(numParent+1)
	for _, node := range nodes {
		children := uniqueSugiNeighbors(node.children)
		parents := uniqueSugiNeighbors(node.parents)
		if len(children) > 0 {
			addMeanDeviation(&model, variables[node], children, variables, childEpsilon)
		}
		if len(parents) > 0 {
			addMeanDeviation(&model, variables[node], parents, variables, parentEpsilon)
		}
	}

	coordinates, err := solveLP(ctx, model, false)
	if err != nil {
		return fmt.Errorf("assign Sugiyama coordinates: %w", err)
	}
	for _, node := range nodes {
		node.x = coordinates[variables[node]]
	}
	start, finish := math.Inf(1), math.Inf(-1)
	for _, layer := range layers {
		first, last := layer[0], layer[len(layer)-1]
		start = math.Min(start, first.x-nodeLength(first)/2)
		finish = math.Max(finish, last.x+nodeLength(last)/2)
	}
	for _, node := range nodes {
		node.x -= start
	}
	if !finite(finish - start) {
		return errors.New("Sugiyama coordinate span is not finite")
	}
	return nil
}

func addMeanDeviation(model *lpModel, nodeIndex int, neighbors []*sugiNode, variables map[*sugiNode]int, epsilon float64) {
	slack := model.variable(epsilon)
	terms := map[int]float64{nodeIndex: 1, slack: 1}
	coefficient := 1 / float64(len(neighbors))
	for _, neighbor := range neighbors {
		terms[variables[neighbor]] -= coefficient
	}
	model.constraint(terms, 0)
	negative := map[int]float64{nodeIndex: -1, slack: 1}
	for _, neighbor := range neighbors {
		negative[variables[neighbor]] += coefficient
	}
	model.constraint(negative, 0)
}

func nodeLength(node *sugiNode) float64 {
	if node.original == nil {
		return 0
	}
	return node.original.size.Height
}
