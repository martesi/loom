package chronolayout

import (
	"fmt"
	"reflect"
	"testing"
)

func TestScoreEvaluatorCacheMatchesFullRecomputation(t *testing.T) {
	boxes := []Box{
		boxAt("a", 0, 0), boxAt("b", 240, 100),
		boxAt("c", 0, 100), boxAt("d", 240, 0),
	}
	edges := []Edge{{ID: "ab", Source: "a", Target: "b"}, {ID: "cd", Source: "c", Target: "d"}}
	layers := map[string]float64{"a": 0, "c": 0, "b": 1, "d": 1}
	evaluator := newScoreEvaluator(edges, layers)
	initial, complete := evaluator.score(boxes, nil)
	if !complete {
		t.Fatal("unbudgeted score did not complete")
	}
	full, err := ScoreChronologicalShape(boxes, edges, layers)
	if err != nil || initial != full {
		t.Fatalf("cached evaluator score %+v differs from full score %+v (err %v)", initial, full, err)
	}
	moved := append([]Box(nil), boxes...)
	moved[1].Y += 50
	updated, complete := evaluator.score(moved, nil)
	if !complete {
		t.Fatal("cached evaluator did not complete after an endpoint moved")
	}
	full, err = ScoreChronologicalShape(moved, edges, layers)
	if err != nil || updated != full {
		t.Fatalf("updated evaluator score %+v differs from recomputation %+v (err %v)", updated, full, err)
	}
}

func TestScoreEvaluatorStopsWhenCrossingWorkBudgetIsExhausted(t *testing.T) {
	boxes := symmetricCrossingBoxes()
	edges := []Edge{{ID: "ab", Source: "a", Target: "b"}, {ID: "cd", Source: "c", Target: "d"}}
	layers := map[string]float64{"a": 0, "c": 0, "b": 1, "d": 1}
	budget := &scoreWorkBudget{remaining: 1}
	score, complete := newScoreEvaluator(edges, layers).score(boxes, budget)
	if complete {
		t.Fatal("crossing work should exhaust a one-unit budget")
	}
	if score != (ShapeScore{}) || budget.remaining != 0 {
		t.Fatalf("incomplete scoring returned %+v with %d units remaining", score, budget.remaining)
	}
}

func TestRefinementStopsAtCandidateEvaluationBudget(t *testing.T) {
	const size = 26
	boxes := make([]Box, 0, size)
	layers := make(map[string]float64, size)
	for index := 0; index < size; index++ {
		id := fmt.Sprintf("n%02d", index)
		boxes = append(boxes, boxAt(id, 0, float64(index*60)))
		layers[id] = 0
	}
	events := 0
	refineChronologicalBoxes(boxes, nil, layers, func(CandidateEvent) { events++ })
	if events != maxRefineAttempts {
		t.Fatalf("got %d completed candidate evaluations, want configured cap %d", events, maxRefineAttempts)
	}
}

func TestRefinementKeepsBaselineWhenInitialScoreExceedsWorkBudget(t *testing.T) {
	const edgeCount = 780
	boxes := make([]Box, 0, edgeCount*2)
	edges := make([]Edge, 0, edgeCount)
	layers := make(map[string]float64, edgeCount*2)
	for index := 0; index < edgeCount; index++ {
		source, target := fmt.Sprintf("s%03d", index), fmt.Sprintf("t%03d", index)
		y := float64(index * 100)
		boxes = append(boxes, boxAt(source, 0, y), boxAt(target, 240, y))
		edges = append(edges, Edge{ID: fmt.Sprintf("e%03d", index), Source: source, Target: target})
		layers[source], layers[target] = 0, 1
	}
	baseline := append([]Box(nil), boxes...)
	refined := refineChronologicalBoxes(boxes, edges, layers, nil)
	if !reflect.DeepEqual(refined, baseline) {
		t.Fatal("refinement changed a layout after its initial score exceeded the work budget")
	}
}
