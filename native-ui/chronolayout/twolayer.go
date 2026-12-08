package chronolayout

import "sort"

func orderSugiByAggregate(layer []*sugiNode, poses map[*sugiNode]float64, hasPose map[*sugiNode]bool) {
	originalIndices := make(map[*sugiNode]int, len(layer))
	assigned := make([]*sugiNode, 0, len(layer))
	unassigned := make([]*sugiNode, 0)
	for index, node := range layer {
		originalIndices[node] = index
		if hasPose[node] {
			assigned = append(assigned, node)
		} else {
			unassigned = append(unassigned, node)
		}
	}
	sort.SliceStable(assigned, func(i, j int) bool { return poses[assigned[i]] < poses[assigned[j]] })
	placements := make([]int, len(unassigned))
	var place func(int, int, int, int)
	place = func(unassignedStart, unassignedEnd, orderedStart, orderedEnd int) {
		if unassignedEnd <= unassignedStart {
			return
		}
		middle := (unassignedStart + unassignedEnd) / 2
		nodeIndex := originalIndices[unassigned[middle]]
		last, bestOffset, bestValue := 0, 0, 0
		for offset := 0; offset <= orderedEnd-orderedStart; offset++ {
			if offset > 0 {
				if originalIndices[assigned[orderedStart+offset-1]] < nodeIndex {
					last--
				} else {
					last++
				}
			}
			if offset == 0 || last < bestValue {
				bestOffset, bestValue = offset, last
			}
		}
		placement := orderedStart + bestOffset
		placements[middle] = placement
		place(unassignedStart, middle, orderedStart, placement)
		place(middle+1, unassignedEnd, placement, orderedEnd)
	}
	place(0, len(unassigned), 0, len(assigned))

	ordered := make([]*sugiNode, 0, len(layer))
	unassignedIndex := 0
	for index, node := range assigned {
		for unassignedIndex < len(unassigned) && placements[unassignedIndex] == index {
			ordered = append(ordered, unassigned[unassignedIndex])
			unassignedIndex++
		}
		ordered = append(ordered, node)
	}
	for unassignedIndex < len(unassigned) && placements[unassignedIndex] == len(assigned) {
		ordered = append(ordered, unassigned[unassignedIndex])
		unassignedIndex++
	}
	copy(layer, ordered)
}
