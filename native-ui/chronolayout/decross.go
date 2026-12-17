package chronolayout

import (
	"context"
	"sort"
)

func decrossSugiLayers(ctx context.Context, layers [][]*sugiNode) {
	best := cloneSugiLayers(layers)
	bestCrossings := countLayerCrossings(layers)
	for _, topDown := range []bool{true, false} {
		initializeDFSOrder(layers, topDown)
		changed := true
		for pass := 0; pass < 24 && changed; pass++ {
			if ctx.Err() != nil {
				return
			}
			changed = false
			for index := 0; index+1 < len(layers); index++ {
				before := append([]*sugiNode(nil), layers[index+1]...)
				orderTwoLayer(layers[index], layers[index+1], true)
				if !sameSugiOrder(before, layers[index+1]) {
					changed = true
				}
			}
			if crossings := countLayerCrossings(layers); crossings < bestCrossings {
				bestCrossings, best = crossings, cloneSugiLayers(layers)
			}
			for index := len(layers) - 1; index > 0; index-- {
				before := append([]*sugiNode(nil), layers[index-1]...)
				orderTwoLayer(layers[index-1], layers[index], false)
				if !sameSugiOrder(before, layers[index-1]) {
					changed = true
				}
			}
			if crossings := countLayerCrossings(layers); crossings < bestCrossings {
				bestCrossings, best = crossings, cloneSugiLayers(layers)
			}
		}
	}
	for i := range layers {
		layers[i] = best[i]
	}
}

func initializeDFSOrder(layers [][]*sugiNode, topDown bool) {
	starts := make([]*sugiNode, 0)
	if topDown {
		for _, layer := range layers {
			for _, node := range layer {
				if len(uniqueSugiNeighbors(node.parents)) == 0 {
					starts = append(starts, node)
				}
			}
		}
	} else {
		for i := len(layers) - 1; i >= 0; i-- {
			for _, node := range layers[i] {
				if len(uniqueSugiNeighbors(node.children)) == 0 {
					starts = append(starts, node)
				}
			}
		}
	}
	sort.SliceStable(starts, func(i, j int) bool {
		if topDown {
			return len(uniqueSugiNeighbors(starts[i].children)) > len(uniqueSugiNeighbors(starts[j].children))
		}
		return len(uniqueSugiNeighbors(starts[i].parents)) > len(uniqueSugiNeighbors(starts[j].parents))
	})
	for i := range layers {
		layers[i] = layers[i][:0]
	}
	stack := append([]*sugiNode(nil), starts...)
	seen := make(map[*sugiNode]bool)
	for len(stack) > 0 {
		last := len(stack) - 1
		node := stack[last]
		stack = stack[:last]
		if seen[node] {
			continue
		}
		seen[node] = true
		if node.original != nil {
			for layer := node.topLayer; layer <= node.bottom; layer++ {
				layers[layer] = append(layers[layer], node)
			}
		} else {
			layers[node.layer] = append(layers[node.layer], node)
		}
		neighbors := node.children
		if !topDown {
			neighbors = node.parents
		}
		neighbors = uniqueSugiNeighbors(neighbors)
		sort.SliceStable(neighbors, func(i, j int) bool {
			if topDown {
				return len(uniqueSugiNeighbors(neighbors[i].children)) > len(uniqueSugiNeighbors(neighbors[j].children))
			}
			return len(uniqueSugiNeighbors(neighbors[i].parents)) > len(uniqueSugiNeighbors(neighbors[j].parents))
		})
		stack = append(stack, neighbors...)
	}
}

func orderTwoLayer(upper, lower []*sugiNode, topDown bool) {
	stationary, reordered := upper, lower
	if !topDown {
		stationary, reordered = lower, upper
	}
	indices := make(map[*sugiNode]int, len(stationary))
	for index, node := range stationary {
		indices[node] = index
	}
	poses := make(map[*sugiNode]float64, len(reordered))
	hasPose := make(map[*sugiNode]bool, len(reordered))
	for _, node := range reordered {
		if stationaryIndex, overlaps := indices[node]; overlaps {
			poses[node], hasPose[node] = float64(stationaryIndex), true
			continue
		}
		neighbors := node.parents
		if !topDown {
			neighbors = node.children
		}
		neighbors = uniqueSugiNeighbors(neighbors)
		values := make([]float64, 0, len(neighbors))
		for _, neighbor := range neighbors {
			if neighborIndex, exists := indices[neighbor]; exists {
				values = append(values, float64(neighborIndex))
			}
		}
		if len(values) > 0 {
			poses[node], hasPose[node] = weightedMedian(values), true
		}
	}
	orderSugiByAggregate(reordered, poses, hasPose)
	swapChange := func(left, right *sugiNode) float64 {
		leftNeighbors, rightNeighbors := left.parents, right.parents
		if !topDown {
			leftNeighbors, rightNeighbors = left.children, right.children
		}
		var delta float64
		for _, a := range uniqueSugiNeighbors(leftNeighbors) {
			for _, b := range uniqueSugiNeighbors(rightNeighbors) {
				if indices[a] > indices[b] {
					delta++
				} else if indices[a] < indices[b] {
					delta--
				}
			}
		}
		return delta
	}
	adjacentSugiSwap(reordered, swapChange)
}

func weightedMedian(values []float64) float64 {
	values = append([]float64(nil), values...)
	sort.Float64s(values)
	count := len(values)
	if count == 2 {
		return (values[0] + values[1]) / 2
	}
	if count > 2 && count%2 == 0 {
		middle := count / 2
		left, right := values[middle-1], values[middle]
		leftDiff, rightDiff := left-values[0], values[count-1]-right
		return (left*rightDiff + right*leftDiff) / (leftDiff + rightDiff)
	}
	return values[(count-1)/2]
}

func adjacentSugiSwap(layer []*sugiNode, change func(*sugiNode, *sugiNode) float64) {
	type bounds struct{ start, end int }
	ranges := []bounds{{0, len(layer)}}
	for len(ranges) > 0 {
		last := len(ranges) - 1
		rangeToProcess := ranges[last]
		ranges = ranges[:last]
		if rangeToProcess.start >= rangeToProcess.end {
			continue
		}
		bestChange, swapAt := 0.0, rangeToProcess.end
		for i := rangeToProcess.start; i < rangeToProcess.end-1; i++ {
			if delta := change(layer[i], layer[i+1]); delta > bestChange {
				bestChange, swapAt = delta, i
			}
		}
		if swapAt != rangeToProcess.end {
			layer[swapAt], layer[swapAt+1] = layer[swapAt+1], layer[swapAt]
			ranges = append(ranges, bounds{rangeToProcess.start, swapAt + 1}, bounds{swapAt + 1, rangeToProcess.end})
		}
	}
}

func countLayerCrossings(layers [][]*sugiNode) int {
	crossings := 0
	for index := 0; index+1 < len(layers); index++ {
		lowerIndices := make(map[*sugiNode]int, len(layers[index+1]))
		for i, node := range layers[index+1] {
			lowerIndices[node] = i
		}
		tree := make([]int, len(layers[index+1])+1)
		total := 0
		for _, node := range layers[index] {
			type link struct{ index, count int }
			links := make([]link, 0, len(node.children))
			for _, child := range uniqueSugiNeighbors(node.children) {
				links = append(links, link{lowerIndices[child] + 1, 1})
			}
			for _, edge := range links {
				atMost := 0
				for position := edge.index; position > 0; position -= position & -position {
					atMost += tree[position]
				}
				crossings += edge.count * (total - atMost)
			}
			for _, edge := range links {
				for position := edge.index; position < len(tree); position += position & -position {
					tree[position] += edge.count
				}
				total += edge.count
			}
		}
	}
	return crossings
}

func cloneSugiLayers(layers [][]*sugiNode) [][]*sugiNode {
	copyOfLayers := make([][]*sugiNode, len(layers))
	for i, layer := range layers {
		copyOfLayers[i] = append([]*sugiNode(nil), layer...)
	}
	return copyOfLayers
}

func sameSugiOrder(first, second []*sugiNode) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}
