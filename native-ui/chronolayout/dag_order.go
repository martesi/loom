package chronolayout

type dagNode struct {
	id       string
	size     Node
	order    int
	layer    int
	outgoing []*dagNode
	incoming []*dagNode
}

type bucketKey struct {
	kind  int
	value int
}

type topoAugmented struct {
	node        *dagNode
	indegree    int
	outdegree   int
	status      int
	currentKey  bucketKey
	wasInBucket bool
}

type orderedBucket struct {
	items []*topoAugmented
}

type directedNodeLink[T comparable] struct {
	source T
	target T
}

type graphComponent[T comparable] struct {
	parent *graphComponent[T]
	node   T
	size   int
}

func graphNodeOrder[T comparable](nodes []T, links []directedNodeLink[T], children, parents func(T) []T) []T {
	components := make([]*graphComponent[T], 0, len(nodes))
	componentOf := make(map[T]*graphComponent[T], len(nodes))
	for _, node := range nodes {
		component := &graphComponent[T]{node: node, size: 1}
		components = append(components, component)
		componentOf[node] = component
	}
	var root func(*graphComponent[T]) *graphComponent[T]
	root = func(component *graphComponent[T]) *graphComponent[T] {
		if component.parent == nil {
			return component
		}
		component.parent = root(component.parent)
		return component.parent
	}
	for _, link := range links {
		source, target := root(componentOf[link.source]), root(componentOf[link.target])
		if source == target {
			continue
		}
		destination, removed := target, source
		if source.size > target.size {
			destination, removed = source, target
		}
		removed.parent = destination
		destination.size += removed.size
		for i, component := range components {
			if component == removed {
				components = append(components[:i], components[i+1:]...)
				break
			}
		}
	}
	ordered := make([]T, 0, len(nodes))
	seen := make(map[T]bool, len(nodes))
	for _, component := range components {
		stack := []T{component.node}
		for len(stack) > 0 {
			last := len(stack) - 1
			node := stack[last]
			stack = stack[:last]
			if seen[node] {
				continue
			}
			seen[node] = true
			ordered = append(ordered, node)
			stack = append(stack, children(node)...)
			stack = append(stack, parents(node)...)
		}
	}
	return ordered
}

func (bucket *orderedBucket) add(item *topoAugmented) {
	if bucket.contains(item) {
		return
	}
	bucket.items = append(bucket.items, item)
}

func (bucket *orderedBucket) contains(item *topoAugmented) bool {
	for _, candidate := range bucket.items {
		if candidate == item {
			return true
		}
	}
	return false
}

func (bucket *orderedBucket) remove(item *topoAugmented) {
	for i, candidate := range bucket.items {
		if candidate == item {
			bucket.items = append(bucket.items[:i], bucket.items[i+1:]...)
			return
		}
	}
}

func (bucket *orderedBucket) pop() *topoAugmented {
	if len(bucket.items) == 0 {
		return nil
	}
	item := bucket.items[0]
	bucket.items = bucket.items[1:]
	return item
}

func (item *topoAugmented) key() bucketKey {
	difference := item.indegree - item.outdegree
	if item.indegree == 0 {
		return bucketKey{kind: -2}
	}
	if item.outdegree == 0 {
		return bucketKey{kind: 2}
	}
	if difference <= 0 {
		return bucketKey{kind: -1, value: -difference}
	}
	return bucketKey{kind: 1, value: difference - 1}
}

func (item *topoAugmented) isTop() bool {
	return item.indegree <= item.outdegree || item.status == 1
}

func topologicalDAG(nodes []*dagNode) []*dagNode {
	augmented := make(map[*dagNode]*topoAugmented, len(nodes))
	topInfinite, bottomInfinite := &orderedBucket{}, &orderedBucket{}
	topFinite, bottomFinite := make([]*orderedBucket, 0), make([]*orderedBucket, 0)
	for _, node := range nodes {
		item := &topoAugmented{node: node, indegree: len(node.incoming), outdegree: len(node.outgoing)}
		augmented[node] = item
		putTopoBucket(item, item.key(), topInfinite, bottomInfinite, &topFinite, &bottomFinite)
	}

	pop := func() *topoAugmented { return nil }
	pop = func() *topoAugmented {
		if item := topInfinite.pop(); item != nil {
			return item
		}
		if item := bottomInfinite.pop(); item != nil {
			return item
		}
		trimEmptyBuckets(&topFinite)
		trimEmptyBuckets(&bottomFinite)
		if len(bottomFinite) > 0 {
			if len(topFinite) > len(bottomFinite) {
				return topFinite[len(topFinite)-1].pop()
			}
			return bottomFinite[len(bottomFinite)-1].pop()
		}
		if len(topFinite) > 0 {
			return topFinite[len(topFinite)-1].pop()
		}
		return nil
	}

	ordered := make([]*dagNode, len(nodes))
	first, last := 0, len(nodes)
	for item := pop(); item != nil; item = pop() {
		index := last - 1
		if item.isTop() {
			index = first
			first++
		} else {
			last--
		}
		item.status = 3
		ordered[index] = item.node
		for _, parent := range item.node.incoming {
			parentItem := augmented[parent]
			moveTopoBucket(parentItem, topInfinite, bottomInfinite, &topFinite, &bottomFinite)
			parentItem.outdegree--
			if parentItem.status != 3 && parentItem.status != 4 {
				putTopoBucket(parentItem, parentItem.key(), topInfinite, bottomInfinite, &topFinite, &bottomFinite)
			}
		}
		for _, child := range item.node.outgoing {
			childItem := augmented[child]
			moveTopoBucket(childItem, topInfinite, bottomInfinite, &topFinite, &bottomFinite)
			childItem.indegree--
			if childItem.status != 3 && childItem.status != 4 {
				putTopoBucket(childItem, childItem.key(), topInfinite, bottomInfinite, &topFinite, &bottomFinite)
			}
		}
	}
	return ordered
}

func putTopoBucket(item *topoAugmented, key bucketKey, topInfinite, bottomInfinite *orderedBucket, topFinite, bottomFinite *[]*orderedBucket) {
	item.currentKey, item.wasInBucket = key, true
	switch key.kind {
	case -2:
		topInfinite.add(item)
	case 2:
		bottomInfinite.add(item)
	case -1, 1:
		buckets, index := topFinite, key.value
		if key.kind == 1 {
			buckets = bottomFinite
		}
		for len(*buckets) <= index {
			*buckets = append(*buckets, &orderedBucket{})
		}
		(*buckets)[index].add(item)
	}
}

func moveTopoBucket(item *topoAugmented, topInfinite, bottomInfinite *orderedBucket, topFinite, bottomFinite *[]*orderedBucket) {
	if !item.wasInBucket {
		return
	}
	switch item.currentKey.kind {
	case -2:
		topInfinite.remove(item)
	case 2:
		bottomInfinite.remove(item)
	case -1, 1:
		buckets, index := topFinite, item.currentKey.value
		if item.currentKey.kind == 1 {
			buckets = bottomFinite
		}
		if index >= 0 && index < len(*buckets) {
			(*buckets)[index].remove(item)
		}
	}
	item.wasInBucket = false
}

func trimEmptyBuckets(buckets *[]*orderedBucket) {
	for len(*buckets) > 0 && len((*buckets)[len(*buckets)-1].items) == 0 {
		*buckets = (*buckets)[:len(*buckets)-1]
	}
}
