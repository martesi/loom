package chronolayout

import (
	"reflect"
	"testing"
)

func TestArrangeSubgraphAnchorsWholeSelectionToItsOriginalTopLeft(t *testing.T) {
	selected := []Box{
		{ID: "3", Width: 110, Height: 60, X: -45, Y: 25},
		{ID: "1", Width: 100, Height: 80, X: 10, Y: -80},
	}
	got, err := ArrangeSubgraph(selected, nil, nil)
	// All-loose Wails layout retains input order and a 40px gap.
	want := map[string]Point{"3": {X: -45, Y: -80}, "1": {X: 105, Y: -80}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("arranged whole selection = %+v (%v), want %+v", got, err, want)
	}
}
