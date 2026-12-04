package main

func (b *board) addEdge(from, to int) bool {
	if from < 0 || to < 0 || from >= len(b.images) || to >= len(b.images) {
		b.message = "An image is unavailable"
		return false
	}
	if from == to {
		b.message = "An image cannot be related to itself"
		return false
	}
	for _, existing := range b.edges {
		if existing == (edge{from, to}) {
			b.message = "This relationship already exists"
			return false
		}
	}
	if b.reaches(to, from) {
		b.message = "This relationship would create a cycle"
		return false
	}
	b.undoEdges = append(b.undoEdges, append([]edge(nil), b.edges...))
	b.edges = append(b.edges, edge{from, to})
	b.message = "Relationship created"
	return true
}

func (b *board) reverseSelectedEdge() bool {
	if b.selectedEdge < 0 || b.selectedEdge >= len(b.edges) {
		return false
	}
	old := b.edges[b.selectedEdge]
	remaining := append([]edge(nil), b.edges[:b.selectedEdge]...)
	remaining = append(remaining, b.edges[b.selectedEdge+1:]...)
	for _, e := range remaining {
		if e == (edge{old.to, old.from}) {
			b.message = "This relationship already exists"
			return false
		}
	}
	current := b.edges
	b.edges = remaining
	cyclic := b.reaches(old.from, old.to)
	b.edges = current
	if cyclic {
		b.message = "This relationship would create a cycle"
		return false
	}
	b.undoEdges = append(b.undoEdges, append([]edge(nil), b.edges...))
	b.edges[b.selectedEdge] = edge{old.to, old.from}
	b.selectedEdge = -1
	b.reverseMode = false
	b.message = "Relationship reversed"
	return true
}

func (b *board) reaches(start, target int) bool {
	seen := make(map[int]bool)
	stack := []int{start}
	for len(stack) > 0 {
		last := len(stack) - 1
		next := stack[last]
		stack = stack[:last]
		if next == target {
			return true
		}
		if seen[next] {
			continue
		}
		seen[next] = true
		for _, e := range b.edges {
			if e.from == next {
				stack = append(stack, e.to)
			}
		}
	}
	return false
}

func (b *board) connected(id int) bool {
	for _, e := range b.edges {
		if e.from == id || e.to == id {
			return true
		}
	}
	return false
}

func (b *board) visible(id int) bool {
	return !b.viewMode || b.connected(id)
}
