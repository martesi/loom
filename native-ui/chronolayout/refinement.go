package chronolayout

import (
	"context"
	"math"
	"sort"
)

type refinementResult struct {
	score     ShapeScore
	accepted  bool
	clearance bool
}

func refineChronologicalBoxes(boxes []Box, edges []Edge, layers map[string]float64, onCandidate func(CandidateEvent)) []Box {
	return refineChronologicalBoxesContext(context.Background(), boxes, edges, layers, onCandidate)
}

func refineChronologicalBoxesContext(ctx context.Context, boxes []Box, edges []Edge, layers map[string]float64, onCandidate func(CandidateEvent)) []Box {
	layerValues := make([]float64, 0)
	seenLayers := make(map[float64]bool)
	for _, box := range boxes {
		if layer, exists := layers[box.ID]; exists && !seenLayers[layer] {
			seenLayers[layer] = true
			layerValues = append(layerValues, layer)
		}
	}
	sort.Float64s(layerValues)
	if len(layerValues) == 0 {
		return boxes
	}
	layerBoxes := make([][]Box, len(layerValues))
	layerIndex := make(map[float64]int, len(layerValues))
	for index, layer := range layerValues {
		layerIndex[layer] = index
	}
	for _, box := range boxes {
		if layer, exists := layers[box.ID]; exists {
			index := layerIndex[layer]
			layerBoxes[index] = append(layerBoxes[index], box)
		}
	}
	blocks := make([][][]Box, len(layerBoxes))
	allBlocks := make([][]Box, 0)
	for index, layer := range layerBoxes {
		blocks[index] = siblingBlocks(layer, edges)
		allBlocks = append(allBlocks, blocks[index]...)
	}

	current := boxes
	work := &scoreWorkBudget{remaining: maxCrossingWork}
	evaluator := newScoreEvaluator(edges, layers)
	best, ok := evaluator.score(current, work)
	if !ok {
		return boxes
	}
	evaluations := 0
	evaluate := func(kind string, candidate []Box) (refinementResult, bool) {
		if ctx.Err() != nil || evaluations >= maxRefineAttempts {
			return refinementResult{}, false
		}
		evaluations++
		if !hasClearance(candidate) {
			return refinementResult{}, true
		}
		score, complete := evaluator.score(candidate, work)
		if !complete {
			return refinementResult{}, false
		}
		accepted := isBetterScore(score, best)
		if onCandidate != nil {
			onCandidate(CandidateEvent{
				Kind: kind, Candidate: candidate, CurrentScore: best,
				CandidateScore: score, Clearance: true, Accepted: accepted,
			})
		}
		return refinementResult{score: score, accepted: accepted, clearance: true}, true
	}

layerSwaps:
	for layerIndex := range blocks {
		layerBlocks := blocks[layerIndex]
		for first := 0; first < len(layerBlocks); first++ {
			for second := first + 1; second < len(layerBlocks); second++ {
				order := append([][]Box(nil), layerBlocks...)
				order[first], order[second] = order[second], order[first]
				candidate := placeLayerOrder(layerBoxes[layerIndex], order, current)
				result, complete := evaluate("layer-swap", candidate)
				if !complete {
					break layerSwaps
				}
				if !result.accepted {
					continue
				}
				current, best = candidate, result.score
				blocks[layerIndex] = order
				layerBlocks = order
				second = first
			}
		}
	}

branchSearch:
	for _, firstEdge := range edges {
		source, hasSource := findBox(current, firstEdge.Source)
		intermediate, hasIntermediate := findBox(current, firstEdge.Target)
		if !hasSource || !hasIntermediate {
			continue
		}
		for _, upperEdge := range edges {
			if upperEdge.Source != intermediate.ID {
				continue
			}
			upperTarget, exists := findBox(current, upperEdge.Target)
			if !exists {
				continue
			}
			targetDY := upperTarget.Y - intermediate.Y
			if targetDY < 0 {
				branchIDs := map[string]bool{source.ID: true, intermediate.ID: true}
				aligned := shiftBoxes(current, branchIDs, targetDY)
				result, complete := evaluate("branch-shift", aligned)
				if !complete {
					break branchSearch
				}
				if result.accepted {
					current, best = aligned, result.score
				}
			}
			intermediateLayer := findLayerForNode(layerBoxes, intermediate.ID)
			sourceLayer := findLayerForNode(layerBoxes, source.ID)
			if intermediateLayer < 0 || sourceLayer < 0 {
				continue
			}
			intermediateBlock := findBlock(blocks[intermediateLayer], intermediate.ID)
			sourceBlock := findBlock(blocks[sourceLayer], source.ID)
			if intermediateBlock < 0 || sourceBlock < 0 {
				continue
			}
			for destination := 0; destination < intermediateBlock; destination++ {
				order := append([][]Box(nil), blocks[intermediateLayer]...)
				branchBlock := order[intermediateBlock]
				order = append(order[:intermediateBlock], order[intermediateBlock+1:]...)
				order = append(order, nil)
				copy(order[destination+1:], order[destination:])
				order[destination] = branchBlock
				reordered := placeLayerOrder(layerBoxes[intermediateLayer], order, current)
				moved, exists := findBox(reordered, intermediate.ID)
				if !exists {
					continue
				}
				dy := moved.Y - intermediate.Y
				if dy >= 0 {
					continue
				}
				sourceIDs := boxIDs(blocks[sourceLayer][sourceBlock])
				candidate := shiftBoxes(reordered, sourceIDs, dy)
				result, complete := evaluate("branch-shift", candidate)
				if !complete {
					break branchSearch
				}
				if !result.accepted {
					continue
				}
				current, best = candidate, result.score
				blocks[intermediateLayer] = order
			}
		}
	}

	for _, block := range allBlocks {
		for _, anchor := range boxes {
			for _, direction := range []float64{-1, 1} {
				currentBlock := boxesWithIDs(current, boxIDs(block))
				if len(currentBlock) == 0 {
					continue
				}
				minY, maxHeight := math.Inf(1), 0.0
				for _, box := range currentBlock {
					minY = math.Min(minY, box.Y)
					maxHeight = math.Max(maxHeight, box.Height)
				}
				anchorBox, exists := findBox(current, anchor.ID)
				if !exists {
					continue
				}
				targetY := anchorBox.Y + anchorBox.Height + verticalGap
				if direction < 0 {
					targetY = anchorBox.Y - verticalGap - maxHeight
				}
				dy := targetY - minY
				if dy == 0 {
					continue
				}
				candidate := shiftBoxes(current, boxIDs(currentBlock), dy)
				result, complete := evaluate("boundary-shift", candidate)
				if !complete {
					return current
				}
				if result.accepted {
					current, best = candidate, result.score
				}
			}
		}
	}
	return current
}

func compareScores(first, second ShapeScore) int {
	if first.Crossings != second.Crossings {
		return first.Crossings - second.Crossings
	}
	if first.SiblingSplits != second.SiblingSplits {
		return first.SiblingSplits - second.SiblingSplits
	}
	if first.Span < second.Span {
		return -1
	}
	if first.Span > second.Span {
		return 1
	}
	return 0
}

func isBetterScore(candidate, baseline ShapeScore) bool {
	return candidate.Crossings <= baseline.Crossings && compareScores(candidate, baseline) < 0
}

func siblingBlocks(layer []Box, edges []Edge) [][]Box {
	parent := make(map[string]string, len(layer))
	for _, box := range layer {
		parent[box.ID] = box.ID
	}
	var root func(string) string
	root = func(id string) string {
		value := parent[id]
		if value == "" || value == id {
			return id
		}
		result := root(value)
		parent[id] = result
		return result
	}
	children := make(map[string][]string)
	seenChildren := make(map[string]map[string]bool)
	sources := make([]string, 0)
	seenSources := make(map[string]bool)
	for _, edge := range edges {
		if seenChildren[edge.Source] == nil {
			seenChildren[edge.Source] = make(map[string]bool)
		}
		if !seenSources[edge.Source] {
			seenSources[edge.Source] = true
			sources = append(sources, edge.Source)
		}
		if !seenChildren[edge.Source][edge.Target] {
			seenChildren[edge.Source][edge.Target] = true
			children[edge.Source] = append(children[edge.Source], edge.Target)
		}
	}
	for _, source := range sources {
		targets := children[source]
		siblings := make([]string, 0, len(targets))
		for _, id := range targets {
			if _, exists := parent[id]; exists {
				siblings = append(siblings, id)
			}
		}
		if len(siblings) > 1 {
			for _, id := range siblings[1:] {
				parent[root(id)] = root(siblings[0])
			}
		}
	}
	groups := make([][]Box, 0)
	groupIndex := make(map[string]int)
	for _, box := range layer {
		key := root(box.ID)
		index, exists := groupIndex[key]
		if !exists {
			index = len(groups)
			groupIndex[key] = index
			groups = append(groups, []Box{})
		}
		groups[index] = append(groups[index], box)
	}
	for _, group := range groups {
		sort.SliceStable(group, func(i, j int) bool { return group[i].Y < group[j].Y })
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i][0].Y < groups[j][0].Y })
	return groups
}

func placeLayerOrder(layer []Box, order [][]Box, current []Box) []Box {
	y := math.Inf(1)
	for _, box := range layer {
		y = math.Min(y, box.Y)
	}
	replacements := make(map[string]Box)
	for _, block := range order {
		for _, item := range block {
			box, exists := findBox(current, item.ID)
			if !exists {
				box = item
			}
			box.Y = y
			replacements[box.ID] = box
			y += box.Height + verticalGap
		}
	}
	result := make([]Box, len(current))
	for i, box := range current {
		if replacement, exists := replacements[box.ID]; exists {
			box = replacement
		}
		result[i] = box
	}
	return result
}

func hasClearance(boxes []Box) bool {
	for first := 0; first < len(boxes); first++ {
		for second := first + 1; second < len(boxes); second++ {
			a, b := boxes[first], boxes[second]
			if a.X+a.Width+gridGap <= b.X || b.X+b.Width+gridGap <= a.X ||
				a.Y+a.Height+verticalGap <= b.Y || b.Y+b.Height+verticalGap <= a.Y {
				continue
			}
			return false
		}
	}
	return true
}

func shiftBoxes(boxes []Box, ids map[string]bool, dy float64) []Box {
	shifted := make([]Box, len(boxes))
	for i, box := range boxes {
		if ids[box.ID] {
			box.Y += dy
		}
		shifted[i] = box
	}
	return shifted
}

func findBox(boxes []Box, id string) (Box, bool) {
	for _, box := range boxes {
		if box.ID == id {
			return box, true
		}
	}
	return Box{}, false
}

func boxIDs(boxes []Box) map[string]bool {
	ids := make(map[string]bool, len(boxes))
	for _, box := range boxes {
		ids[box.ID] = true
	}
	return ids
}

func boxesWithIDs(boxes []Box, ids map[string]bool) []Box {
	selected := make([]Box, 0, len(ids))
	for _, box := range boxes {
		if ids[box.ID] {
			selected = append(selected, box)
		}
	}
	return selected
}

func findLayerForNode(layers [][]Box, id string) int {
	for index, layer := range layers {
		for _, box := range layer {
			if box.ID == id {
				return index
			}
		}
	}
	return -1
}

func findBlock(blocks [][]Box, id string) int {
	for index, block := range blocks {
		for _, box := range block {
			if box.ID == id {
				return index
			}
		}
	}
	return -1
}
