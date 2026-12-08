package chronolayout

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

func TestFiveNodeP1RefinementWailsParity(t *testing.T) {
	fixture := readGoldenFixture(t, "refinement-b.json")
	result, err := LayoutChronologicalGraph(fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result, fixture.Expected) {
		t.Fatal("projection differs from the Wails refinement-B golden")
	}
	boxes := result.Components[0].Boxes
	variantY := []float64{mustFindBox(t, boxes, "b").Y, mustFindBox(t, boxes, "c").Y, mustFindBox(t, boxes, "d").Y}
	sort.Float64s(variantY)
	if !reflect.DeepEqual(variantY, []float64{0, 150, 300}) {
		t.Fatalf("sibling rows are %v, want [0 150 300]", variantY)
	}
	if got := mustFindBox(t, boxes, "x").Y; got != 300 {
		t.Fatalf("x.y is %g, want 300", got)
	}
	score, err := ScoreChronologicalShape(boxes, fixture.Input.Edges, map[string]float64{
		"a": 0, "x": 0, "b": 1, "c": 1, "d": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if score.Span != 300 {
		t.Fatalf("vertical span score is %g, want 300", score.Span)
	}
	if score.Crossings != 0 {
		t.Fatalf("shape score has %d crossings, want 0", score.Crossings)
	}
	if got, err := RenderedBezierCrossings(boxes, fixture.Input.Edges, 0); err != nil || got != 0 {
		t.Fatalf("recursive crossing oracle got %d crossings, err %v", got, err)
	}
	assertBoxesHaveClearance(t, boxes, 0)
	assertEdgesAdvanceLeftToRight(t, boxes, fixture.Input.Edges)

	reversed := fixture.Input
	reversed.Nodes = reverseNodes(fixture.Input.Nodes)
	reversed.Edges = reverseEdges(fixture.Input.Edges)
	permuted, err := LayoutChronologicalGraph(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(permuted, result) {
		t.Fatal("reversing input order changed the P1 projection")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var roundTripped Projection
	if err := json.Unmarshal(encoded, &roundTripped); err != nil {
		t.Fatal(err)
	}
	modifiedPrevious := roundTripped
	modifiedPrevious.Components = append([]Component(nil), roundTripped.Components...)
	modifiedPrevious.Components[0].Boxes = append([]Box(nil), roundTripped.Components[0].Boxes...)
	cachedBox, found := findBox(modifiedPrevious.Components[0].Boxes, "b")
	if !found {
		t.Fatal("round-tripped projection has no b box")
	}
	for index := range modifiedPrevious.Components[0].Boxes {
		if modifiedPrevious.Components[0].Boxes[index].ID == "b" {
			modifiedPrevious.Components[0].Boxes[index].X = cachedBox.X + 400
		}
	}
	cachedInput := fixture.Input
	cachedInput.Previous = &modifiedPrevious
	cached, err := LayoutChronologicalGraph(cachedInput)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustFindBox(t, cached.Components[0].Boxes, "b").X; got != cachedBox.X+400 {
		t.Fatalf("matching Previous projection was not reused: b.x=%g", got)
	}
}

func TestEightNodeBranchRefinementDecisionsMatchWails(t *testing.T) {
	fixture := readGoldenFixture(t, "refinement-a.json")
	validated, err := validateInput(fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	groups := connectedComponents(validated, fixture.Input.Edges)
	if len(groups) != 1 {
		t.Fatalf("got %d weak components, want one", len(groups))
	}
	positions, layers, err := computeSubgraphLayout(groups[0].nodes, groups[0].edges)
	if err != nil {
		t.Fatal(err)
	}
	baseline := make([]Box, 0, len(groups[0].nodes))
	for _, node := range groups[0].nodes {
		position := positions[node.ID]
		baseline = append(baseline, Box{ID: node.ID, Width: node.Width, Height: node.Height, X: position.X, Y: position.Y})
	}
	baselineScore, err := ScoreChronologicalShape(baseline, groups[0].edges, layers)
	if err != nil {
		t.Fatal(err)
	}
	if baselineScore.Crossings != 0 {
		t.Fatalf("solver baseline has %d crossings, want 0", baselineScore.Crossings)
	}
	if crossings, err := RenderedBezierCrossings(baseline, groups[0].edges, 0); err != nil || crossings != 0 {
		t.Fatalf("solver baseline crossing oracle got %d, err %v", crossings, err)
	}
	events := make([]CandidateEvent, 0)
	refineChronologicalBoxes(baseline, groups[0].edges, layers, func(event CandidateEvent) {
		events = append(events, event)
	})

	accepted := findBranchEvent(events, func(event CandidateEvent) bool {
		c, hasC := findBox(event.Candidate, "c")
		f, hasF := findBox(event.Candidate, "f")
		baseC, baseHasC := findBox(baseline, "c")
		baseF, baseHasF := findBox(baseline, "f")
		return event.Accepted && hasC && hasF && baseHasC && baseHasF &&
			c.Y < baseC.Y && f.Y < baseF.Y && event.CandidateScore.Span < baselineScore.Span &&
			event.CandidateScore.Crossings == 0
	})
	if accepted == nil {
		t.Fatal("no accepted upward c/f branch shift reduced span without crossings")
	}
	if crossings, err := RenderedBezierCrossings(accepted.Candidate, groups[0].edges, 0); err != nil || crossings != 0 {
		t.Fatalf("accepted branch crossing oracle got %d, err %v", crossings, err)
	}

	rejected := findBranchEvent(events, func(event CandidateEvent) bool {
		e, hasE := findBox(event.Candidate, "e")
		f, hasF := findBox(event.Candidate, "f")
		baseE, baseHasE := findBox(baseline, "e")
		baseF, baseHasF := findBox(baseline, "f")
		return event.Clearance && !event.Accepted && event.CurrentScore.Crossings == 0 &&
			event.CandidateScore.Crossings > 0 && event.CandidateScore.Span < event.CurrentScore.Span &&
			hasE && hasF && baseHasE && baseHasF && e.Y < baseE.Y && f.Y < baseF.Y
	})
	if rejected == nil {
		t.Fatal("no clear, shorter-span e/f branch shift was rejected for crossing")
	}
	if crossings, err := RenderedBezierCrossings(rejected.Candidate, groups[0].edges, 0); err != nil || crossings == 0 {
		t.Fatalf("rejected branch crossing oracle got %d, err %v; want a crossing", crossings, err)
	}

	result, err := LayoutChronologicalGraph(fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	finalBoxes := result.Components[0].Boxes
	finalScore, err := ScoreChronologicalShape(finalBoxes, groups[0].edges, layers)
	if err != nil {
		t.Fatal(err)
	}
	if finalScore.Crossings != 0 || finalScore.Span >= baselineScore.Span {
		t.Fatalf("final refinement score %+v did not improve baseline %+v", finalScore, baselineScore)
	}
	for _, id := range []string{"c", "f"} {
		if mustFindBox(t, finalBoxes, id).Y >= mustFindBox(t, baseline, id).Y {
			t.Errorf("final %s box did not move above its solver position", id)
		}
	}
	if crossings, err := RenderedBezierCrossings(finalBoxes, groups[0].edges, 0); err != nil || crossings != 0 {
		t.Fatalf("final recursive crossing oracle got %d, err %v", crossings, err)
	}
}

func mustFindBox(t *testing.T, boxes []Box, id string) Box {
	t.Helper()
	box, exists := findBox(boxes, id)
	if !exists {
		t.Fatalf("missing box %q", id)
	}
	return box
}

func assertEdgesAdvanceLeftToRight(t *testing.T, boxes []Box, edges []Edge) {
	t.Helper()
	for _, edge := range edges {
		source := mustFindBox(t, boxes, edge.Source)
		target := mustFindBox(t, boxes, edge.Target)
		if source.X+source.Width > target.X {
			t.Errorf("edge %s does not advance left to right: source=%+v target=%+v", edge.ID, source, target)
		}
	}
}

func reverseNodes(nodes []Node) []Node {
	reversed := append([]Node(nil), nodes...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	return reversed
}

func reverseEdges(edges []Edge) []Edge {
	reversed := append([]Edge(nil), edges...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	return reversed
}

func findBranchEvent(events []CandidateEvent, match func(CandidateEvent) bool) *CandidateEvent {
	for index := range events {
		if events[index].Kind == "branch-shift" && match(events[index]) {
			return &events[index]
		}
	}
	return nil
}
