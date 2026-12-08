package chronolayout

import (
	"math"
	"testing"
)

func TestRefinementRejectsShorterLayoutWithNewRenderedCrossing(t *testing.T) {
	boxes := []Box{
		boxAt("a", 0, 500), boxAt("b", 0, 400), boxAt("c", 0, 0),
		boxAt("d", 240, 600), boxAt("e", 240, 400), boxAt("f", 240, 300),
	}
	edges := []Edge{{ID: "ad", Source: "a", Target: "d"}, {ID: "be", Source: "b", Target: "e"}, {ID: "cf", Source: "c", Target: "f"}}
	layers := map[string]float64{"a": 0, "b": 0, "c": 0, "d": 1, "e": 1, "f": 1}
	initial, err := ScoreChronologicalShape(boxes, edges, layers)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Crossings != 0 {
		t.Fatalf("baseline has %d crossings, want 0", initial.Crossings)
	}
	var found *CandidateEvent
	refineChronologicalBoxes(boxes, edges, layers, func(event CandidateEvent) {
		if event.Kind == "boundary-shift" && event.Candidate[2].Y == 560 {
			copy := event
			found = &copy
		}
	})
	if found == nil {
		t.Fatal("refinement did not inspect the expected boundary shift")
	}
	if found.Accepted || !found.Clearance {
		t.Fatalf("crossing candidate decision is wrong: %+v", *found)
	}
	if found.CandidateScore.Crossings == 0 || found.CandidateScore.Span >= initial.Span {
		t.Fatalf("candidate should be shorter but introduce a crossing: %+v", found.CandidateScore)
	}
	actual, err := RenderedBezierCrossings(found.Candidate, edges, 0)
	if err != nil {
		t.Fatal(err)
	}
	if actual != found.CandidateScore.Crossings {
		t.Fatalf("rendered oracle found %d crossings; score found %d", actual, found.CandidateScore.Crossings)
	}
}

func TestRefinementDetectsRenderedCrossingMissedByEndpointChords(t *testing.T) {
	boxes := []Box{
		boxAt("n0", 45, 810), boxAt("n1", 45, 360), boxAt("n2", 15, 180), boxAt("n3", 30, 810),
		boxAt("n4", 210, 540), boxAt("n5", 225, 270), boxAt("n6", 195, 0), boxAt("n7", 195, 180),
	}
	edges := []Edge{
		{ID: "e0", Source: "n2", Target: "n5"}, {ID: "e1", Source: "n0", Target: "n7"},
		{ID: "e2", Source: "n1", Target: "n5"}, {ID: "e3", Source: "n0", Target: "n5"},
		{ID: "e4", Source: "n2", Target: "n7"}, {ID: "e5", Source: "n1", Target: "n7"},
		{ID: "e6", Source: "n3", Target: "n7"}, {ID: "e7", Source: "n2", Target: "n6"},
	}
	layers := make(map[string]float64, len(boxes))
	for index, box := range boxes {
		if index < 4 {
			layers[box.ID] = 0
		} else {
			layers[box.ID] = 1
		}
	}
	var found *CandidateEvent
	refineChronologicalBoxes(boxes, edges, layers, func(event CandidateEvent) {
		if event.Clearance && !event.Accepted && event.CandidateScore.Crossings > 0 && chordCrossings(event.Candidate, edges) == 0 {
			crossings, err := RenderedBezierCrossings(event.Candidate, edges, 0)
			if err == nil && crossings > 0 {
				copy := event
				found = &copy
			}
		}
	})
	if found == nil {
		t.Fatal("no reachable candidate had a rendered crossing without a chord crossing")
	}
}

func TestRefinementRepairsSymmetricRenderedCrossing(t *testing.T) {
	boxes := symmetricCrossingBoxes()
	edges := []Edge{{ID: "ab", Source: "a", Target: "b"}, {ID: "cd", Source: "c", Target: "d"}}
	layers := map[string]float64{"a": 0, "c": 0, "b": 1, "d": 1}
	before, err := ScoreChronologicalShape(boxes, edges, layers)
	if err != nil {
		t.Fatal(err)
	}
	if before.Crossings == 0 {
		t.Fatal("expected the symmetric curves to cross")
	}
	want, err := RenderedBezierCrossings(boxes, edges, 0)
	if err != nil || want != before.Crossings {
		t.Fatalf("rendered oracle got %d crossings (err %v), score got %d", want, err, before.Crossings)
	}
	refined := refineChronologicalBoxes(boxes, edges, layers, nil)
	after, err := ScoreChronologicalShape(refined, edges, layers)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := RenderedBezierCrossings(refined, edges, 0)
	if err != nil || actual != after.Crossings || after.Crossings >= before.Crossings {
		t.Fatalf("refinement/oracle mismatch: before %+v after %+v oracle %d err %v", before, after, actual, err)
	}
}

func TestRenderedBezierOracleIgnoresSharedEndpointContacts(t *testing.T) {
	testCases := []struct {
		name  string
		boxes []Box
		edges []Edge
	}{
		{
			name:  "shared source",
			boxes: []Box{boxAt("s", 0, 0), boxAt("a", 240, 100), boxAt("b", 240, -100)},
			edges: []Edge{{ID: "sa", Source: "s", Target: "a"}, {ID: "sb", Source: "s", Target: "b"}},
		},
		{
			name:  "shared target",
			boxes: []Box{boxAt("t", 240, 0), boxAt("a", 0, 100), boxAt("b", 0, -100)},
			edges: []Edge{{ID: "at", Source: "a", Target: "t"}, {ID: "bt", Source: "b", Target: "t"}},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := RenderedBezierCrossings(testCase.boxes, testCase.edges, 0)
			if err != nil || got != 0 {
				t.Fatalf("got %d crossings, err %v; shared endpoint contact is not a crossing", got, err)
			}
		})
	}
}

func TestRenderedBezierOracleCountsInteriorCrossingFromSharedSource(t *testing.T) {
	boxes := []Box{boxAt("s", 0, -10), boxAt("a", 345.4227, 171.9203), boxAt("b", 159.918, 13.6628)}
	edges := []Edge{{ID: "sa", Source: "s", Target: "a"}, {ID: "sb", Source: "s", Target: "b"}}
	layers := map[string]float64{"s": 0, "a": 1, "b": 1}
	score, err := ScoreChronologicalShape(boxes, edges, layers)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := RenderedBezierCrossings(boxes, edges, 0)
	if err != nil || actual == 0 || actual != score.Crossings {
		t.Fatalf("score=%d oracle=%d err=%v; want a matching interior crossing", score.Crossings, actual, err)
	}
}

func TestRenderedBezierOracleMatchesReactFlowBackwardControlOffset(t *testing.T) {
	boxes := []Box{
		{ID: "a", X: 82, Y: 40, Width: 40, Height: 20},
		{ID: "d", X: 134, Y: 40, Width: 40, Height: 20},
		{ID: "b", X: 216, Y: -10, Width: 40, Height: 20},
		{ID: "c", X: 0, Y: 90, Width: 40, Height: 20},
	}
	edges := []Edge{
		{ID: "forward", Source: "a", Target: "d"},
		{ID: "backward", Source: "b", Target: "c"},
	}
	byID := make(map[string]Box, len(boxes))
	for _, box := range boxes {
		byID[box.ID] = box
	}
	// Golden control points from getBezierPath(source=right, target=left).
	want := map[string]cubicBezier{
		"forward":  {{x: 122, y: 50}, {x: 128, y: 50}, {x: 128, y: 50}, {x: 134, y: 50}},
		"backward": {{x: 256, y: 0}, {x: 356, y: 0}, {x: -100, y: 100}, {x: 0, y: 100}},
	}
	for _, edge := range edges {
		curve := renderedBezierCurveFor(edge, byID[edge.Source], byID[edge.Target])
		if curve.curve != want[edge.ID] {
			t.Errorf("%s oracle cubic = %#v, want Wails getBezierPath golden %#v", edge.ID, curve.curve, want[edge.ID])
		}
	}
	crossings, err := RenderedBezierCrossings(boxes, edges, 0)
	if err != nil || crossings != 1 {
		t.Fatalf("oracle found %d backward-edge crossings, err=%v; want the single painter crossing", crossings, err)
	}
}

func TestRenderedBezierOracleIsStableForNearMissesAndTolerances(t *testing.T) {
	edges := []Edge{{ID: "ab", Source: "a", Target: "b"}, {ID: "cd", Source: "c", Target: "d"}}
	for _, offset := range []float64{0, 0.001} {
		boxes := []Box{boxAt("a", 0, 0), boxAt("b", 240, 0), boxAt("c", 0, 20+offset), boxAt("d", 240, 20+offset)}
		for _, tolerance := range []float64{1e-4, 2.5e-5} {
			got, err := RenderedBezierCrossings(boxes, edges, tolerance)
			if err != nil || got != 0 {
				t.Fatalf("offset %g tolerance %g: got %d crossings, err %v", offset, tolerance, got, err)
			}
		}
	}
	for _, tolerance := range []float64{math.NaN(), math.Inf(1), -1} {
		if _, err := RenderedBezierCrossings(nil, nil, tolerance); err == nil {
			t.Fatalf("tolerance %g should be rejected", tolerance)
		}
	}
}

func TestDeCasteljauSubdivisionUsesExactMidpoint(t *testing.T) {
	curve := cubicBezier{{x: 0, y: 2}, {x: 3, y: 8}, {x: 9, y: -4}, {x: 12, y: 1}}
	left, right := splitBezier(curve)
	middle := cubicPoint(curve[0], curve[1], curve[2], curve[3], 0.5, 0.5)
	if left[0] != curve[0] || right[3] != curve[3] || left[3] != middle || right[0] != middle {
		t.Fatalf("split does not preserve the cubic midpoint: left=%+v right=%+v middle=%+v", left, right, middle)
	}
}

func TestRenderedBezierCrossingsSkipsMissingEndpoints(t *testing.T) {
	count, err := RenderedBezierCrossings([]Box{boxAt("a", 0, 0)}, []Edge{{ID: "ab", Source: "a", Target: "missing"}}, 0)
	if err != nil || count != 0 {
		t.Fatalf("got %d crossings, err %v; edges without both boxes are ignored", count, err)
	}
}

func boxAt(id string, x, y float64) Box {
	return Box{ID: id, X: x, Y: y, Width: 40, Height: 20}
}

func symmetricCrossingBoxes() []Box {
	return []Box{boxAt("a", 0, 0), boxAt("b", 240, 100), boxAt("c", 0, 100), boxAt("d", 240, 0)}
}

func chordCrossings(boxes []Box, edges []Edge) int {
	byID := make(map[string]Box, len(boxes))
	for _, box := range boxes {
		byID[box.ID] = box
	}
	count := 0
	for first := 0; first < len(edges); first++ {
		for second := first + 1; second < len(edges); second++ {
			a, b := byID[edges[first].Source], byID[edges[first].Target]
			c, d := byID[edges[second].Source], byID[edges[second].Target]
			p1 := curvePoint{x: a.X + a.Width, y: a.Y + a.Height/2}
			p2 := curvePoint{x: b.X, y: b.Y + b.Height/2}
			p3 := curvePoint{x: c.X + c.Width, y: c.Y + c.Height/2}
			p4 := curvePoint{x: d.X, y: d.Y + d.Height/2}
			if orient(p1, p2, p3)*orient(p1, p2, p4) < 0 && orient(p3, p4, p1)*orient(p3, p4, p2) < 0 {
				count++
			}
		}
	}
	return count
}

func orient(a, b, c curvePoint) float64 {
	return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x)
}
