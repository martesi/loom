package chronolayout

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type goldenFixture struct {
	Input    Input      `json:"input"`
	Expected Projection `json:"expected"`
}

func TestWailsGoldenLayouts(t *testing.T) {
	paths, err := filepath.Glob("testdata/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no Wails golden fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var fixture goldenFixture
			if err := json.Unmarshal(data, &fixture); err != nil {
				t.Fatal(err)
			}
			groups := connectedComponents(mustValidatedNodes(t, fixture.Input), fixture.Input.Edges)
			if len(groups) > 0 {
				positions, layers, err := computeSubgraphLayout(groups[0].nodes, groups[0].edges)
				t.Logf("solver positions=%#v layers=%#v err=%v", positions, layers, err)
				if filepath.Base(path) == "refinement-a.json" {
					debugSugiOrder(t, groups[0])
				}
			}
			got, err := LayoutChronologicalGraph(fixture.Input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, fixture.Expected) {
				want, _ := json.MarshalIndent(fixture.Expected, "", "  ")
				actual, _ := json.MarshalIndent(got, "", "  ")
				t.Fatalf("projection mismatch\nwant: %s\n got: %s", want, actual)
			}
		})
	}
}

func debugSugiOrder(t *testing.T, group componentInput) {
	t.Helper()
	byID := make(map[string]*dagNode)
	nodes := make([]*dagNode, 0)
	graphLinks := make([]directedNodeLink[*dagNode], 0, len(group.edges))
	get := func(id string) *dagNode {
		if byID[id] == nil {
			byID[id] = &dagNode{id: id}
			nodes = append(nodes, byID[id])
		}
		return byID[id]
	}
	for _, edge := range group.edges {
		source, target := get(edge.Source), get(edge.Target)
		if hasDAGEdge(source.outgoing, target) {
			continue
		}
		source.outgoing = append(source.outgoing, target)
		target.incoming = append(target.incoming, source)
		graphLinks = append(graphLinks, directedNodeLink[*dagNode]{source: source, target: target})
	}
	nodes = graphNodeOrder(nodes, graphLinks, dagChildren, dagParents)
	for _, node := range nodes {
		node.layer = int(node.id[0] - 'a')
		node.size = Node{ID: node.id, Width: 100, Height: 60}
	}
	layers, actuals, err := buildSugiLayers(nodes, 7)
	if err != nil {
		t.Fatal(err)
	}
	logSugiLayers := func(stage string) {
		for i, layer := range layers {
			labels := make([]string, len(layer))
			for j, node := range layer {
				labels[j] = node.edgeLabel
				if node.original != nil {
					labels[j] = node.original.id
				}
			}
			t.Logf("%s layer %d: %v", stage, i, labels)
		}
	}
	logSugiLayers("init")
	assignSugiLayerCoordinates(layers)
	decrossSugiLayers(layers)
	logSugiLayers("decross")
	if err := assignSugiCoordinates(layers); err != nil {
		t.Fatal(err)
	}
	for id, node := range actuals {
		t.Logf("coord %s: x=%g y=%g", id.id, node.x, node.y)
	}
}

func hasDAGEdge(edges []*dagNode, target *dagNode) bool {
	for _, edge := range edges {
		if edge == target {
			return true
		}
	}
	return false
}

func mustValidatedNodes(t *testing.T, input Input) map[string]Node {
	t.Helper()
	nodes, err := validateInput(input)
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}
