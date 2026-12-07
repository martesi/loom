package chronolayout

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLayoutCachePreservesMatchingProjection(t *testing.T) {
	fixture := readGoldenFixture(t, "previous-cache.json")
	got, err := LayoutChronologicalGraph(fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, fixture.Expected) {
		t.Fatalf("cached projection changed: got %#v, want %#v", got, fixture.Expected)
	}
	box, found := findBox(got.Components[0].Boxes, "f")
	if !found || box.X != 800 || box.Y != 225 {
		t.Fatalf("cached node position was not retained: %+v", box)
	}
}

func TestLayoutWrappingKeepsComponentsWholeAndClear(t *testing.T) {
	fixture := readGoldenFixture(t, "wrapping.json")
	got, err := LayoutChronologicalGraph(fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Components) != 3 {
		t.Fatalf("got %d components, want 3", len(got.Components))
	}
	for _, component := range got.Components {
		if len(component.Boxes) != 2 {
			t.Fatalf("component was split: %+v", component)
		}
	}
	assertBoxesHaveClearance(t, allProjectionBoxes(got), gridGap)
}

func TestLayoutComponentAndInputOrderingGoldens(t *testing.T) {
	for _, name := range []string{"multi-component-ordering.json", "reversed-input.json"} {
		t.Run(name, func(t *testing.T) {
			fixture := readGoldenFixture(t, name)
			got, err := LayoutChronologicalGraph(fixture.Input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, fixture.Expected) {
				t.Fatalf("projection differs from Wails golden")
			}
		})
	}
}

func TestSnapIntegerNoisePreservesMeaningfulFractions(t *testing.T) {
	if got := snapIntegerNoise(40-1e-13, 1120); got != 40 {
		t.Fatalf("did not remove floating-point residue: %.17g", got)
	}
	fractional := 1e12 + 1.0/1024
	if got := snapIntegerNoise(fractional, 1e12); got != fractional {
		t.Fatalf("snapped a representable fractional coordinate: %.17g", got)
	}
	if got := snapIntegerNoise(0.25, 1); got != 0.25 {
		t.Fatalf("changed a fractional coordinate: %.17g", got)
	}
}

func TestLayoutValidationRejectsInvalidInputs(t *testing.T) {
	base := Input{
		Nodes: []Node{{ID: "a", Width: 40, Height: 20}, {ID: "b", Width: 40, Height: 20}},
		Edges: []Edge{{ID: "ab", Source: "a", Target: "b", PairingOrder: 0}},
	}
	width := func(value float64) *float64 { return &value }
	point := func(x, y float64) *Point { return &Point{X: x, Y: y} }
	badPrevious := &Projection{Components: []Component{{Boxes: []Box{{
		ID: "a", Width: 40, Height: 20, X: maxLayoutPosition * 2,
	}}}}}
	tooLarge := []Node{{ID: "a", Width: 5e11, Height: 5e11}, {ID: "b", Width: 5e11, Height: 5e11}}
	cases := []struct {
		name string
		edit func(*Input)
	}{
		{"duplicate node", func(input *Input) { input.Nodes = append(input.Nodes, input.Nodes[0]) }},
		{"invalid size", func(input *Input) { input.Nodes[0].Width = math.NaN() }},
		{"nonpositive size", func(input *Input) { input.Nodes[0].Height = 0 }},
		{"dimension budget", func(input *Input) { input.Nodes = tooLarge }},
		{"duplicate edge", func(input *Input) { input.Edges = append(input.Edges, input.Edges[0]) }},
		{"missing source", func(input *Input) { input.Edges[0].Source = "missing" }},
		{"missing target", func(input *Input) { input.Edges[0].Target = "missing" }},
		{"nonfinite pairing order", func(input *Input) { input.Edges[0].PairingOrder = math.Inf(1) }},
		{"cycle", func(input *Input) { input.Edges = append(input.Edges, Edge{ID: "ba", Source: "b", Target: "a"}) }},
		{"invalid previous bounds", func(input *Input) { input.Previous = badPrevious }},
		{"invalid staging center", func(input *Input) { input.StagingCenter = point(math.NaN(), 0) }},
		{"staging center range", func(input *Input) { input.StagingCenter = point(maxLayoutPosition*2, 0) }},
		{"invalid layout width", func(input *Input) { input.LayoutWidth = width(0) }},
		{"invalid group spacing", func(input *Input) { input.GroupSpacing = width(-1) }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			input := base
			input.Nodes = append([]Node(nil), base.Nodes...)
			input.Edges = append([]Edge(nil), base.Edges...)
			testCase.edit(&input)
			if _, err := LayoutChronologicalGraph(input); err == nil {
				t.Fatal("expected invalid input error")
			}
		})
	}
}

func TestLayoutValidationRejectsInvalidUTF8IDs(t *testing.T) {
	invalidID := string([]byte{0xff})
	base := Input{
		Nodes: []Node{{ID: "a", Width: 40, Height: 20}, {ID: "b", Width: 40, Height: 20}},
		Edges: []Edge{{ID: "ab", Source: "a", Target: "b", PairingOrder: 0}},
	}
	cases := []struct {
		name string
		edit func(*Input)
		want string
	}{
		{"node ID", func(input *Input) { input.Nodes[0].ID = invalidID }, "node ID is not valid UTF-8"},
		{"edge ID", func(input *Input) { input.Edges[0].ID = invalidID }, "edge ID is not valid UTF-8"},
		{"source endpoint ID", func(input *Input) { input.Edges[0].Source = invalidID }, "endpoint ID for edge"},
		{"target endpoint ID", func(input *Input) { input.Edges[0].Target = invalidID }, "endpoint ID for edge"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			input := base
			input.Nodes = append([]Node(nil), base.Nodes...)
			input.Edges = append([]Edge(nil), base.Edges...)
			testCase.edit(&input)
			_, err := LayoutChronologicalGraph(input)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("got error %v, want one containing %q", err, testCase.want)
			}
		})
	}
}

func TestLayoutValidationRejectsInvalidUTF8PreviousBoxID(t *testing.T) {
	input := Input{
		Nodes: []Node{{ID: "a", Width: 40, Height: 20}, {ID: "b", Width: 40, Height: 20}},
		Edges: []Edge{{ID: "ab", Source: "a", Target: "b", PairingOrder: 0}},
	}
	previous, err := LayoutChronologicalGraph(input)
	if err != nil {
		t.Fatal(err)
	}
	matchingSignature := previous.Components[0].Signature
	previous.Components[0].Boxes = append([]Box(nil), previous.Components[0].Boxes...)
	previous.Components[0].Boxes[0].ID = string([]byte{0xff})
	if previous.Components[0].Signature != matchingSignature {
		t.Fatal("test setup changed the matching component signature")
	}
	input.Previous = &previous
	if _, err := LayoutChronologicalGraph(input); err == nil || !strings.Contains(err.Error(), "box ID is not valid UTF-8") {
		t.Fatalf("got error %v, want invalid Previous box ID rejection", err)
	}
}

func readGoldenFixture(t *testing.T, name string) goldenFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var fixture goldenFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func allProjectionBoxes(projection Projection) []Box {
	boxes := append([]Box(nil), projection.Staged...)
	for _, component := range projection.Components {
		boxes = append(boxes, component.Boxes...)
	}
	return boxes
}

func assertBoxesHaveClearance(t *testing.T, boxes []Box, gap float64) {
	t.Helper()
	for first := 0; first < len(boxes); first++ {
		for second := first + 1; second < len(boxes); second++ {
			a, b := boxes[first], boxes[second]
			clear := a.X+a.Width+gap <= b.X || b.X+b.Width+gap <= a.X ||
				a.Y+a.Height+gap <= b.Y || b.Y+b.Height+gap <= a.Y
			if !clear {
				t.Fatalf("boxes lack %.0f-unit clearance: %+v and %+v", gap, a, b)
			}
		}
	}
}
