package nativeui

import (
	"fmt"
	"math"
	"strconv"
	"testing"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

func TestSpreadEditLayoutMatchesWailsLooseAndClusterGolden(t *testing.T) {
	loose := []chronolayout.Node{{ID: "loose", Width: 100, Height: 60}}
	projection, err := chronolayout.LayoutChronologicalGraph(chronolayout.Input{
		Nodes: loose, StagingCenter: &chronolayout.Point{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Staged) != 1 || projection.Staged[0] != (chronolayout.Box{ID: "loose", Width: 100, Height: 60, X: -50, Y: -30}) {
		t.Fatalf("Wails one-loose staging golden = %#v", projection.Staged)
	}

	nodes := []chronolayout.Node{
		{ID: "a", Width: 100, Height: 60}, {ID: "b", Width: 130, Height: 80},
		{ID: "c", Width: 90, Height: 50}, {ID: "d", Width: 140, Height: 70},
		{ID: "e", Width: 80, Height: 90}, {ID: "loose-a", Width: 120, Height: 100},
		{ID: "loose-b", Width: 90, Height: 70},
	}
	width, gap := 2200.0, 180.0
	linked, err := chronolayout.LayoutChronologicalGraph(chronolayout.Input{
		Nodes: nodes[:5], Edges: []chronolayout.Edge{
			{ID: "ab", Source: "a", Target: "b", PairingOrder: 1},
			{ID: "cd", Source: "c", Target: "d", PairingOrder: 2},
			{ID: "de", Source: "d", Target: "e", PairingOrder: 3},
		}, LayoutWidth: &width, GroupSpacing: &gap,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := spreadEditLayout(nodes, linked, gap)
	if err != nil {
		t.Fatal(err)
	}
	byID := modeBoxesByID(got)
	central := modeBounds([]chronolayout.Box{byID["loose-a"], byID["loose-b"]})
	if math.Abs((central.left+central.right)/2) > 1e-8 || math.Abs((central.top+central.bottom)/2) > 1e-8 {
		t.Fatalf("Wails staged loose bounds are not centered at origin: %#v", central)
	}
	if err := assertModeClusterPreserved(byID, linked.Components); err != nil {
		t.Fatal(err)
	}
	movedClusters := make([]modeRect, len(linked.Components))
	for componentIndex, component := range linked.Components {
		moved := make([]chronolayout.Box, 0, len(component.Boxes))
		for _, box := range component.Boxes {
			moved = append(moved, byID[box.ID])
		}
		cluster := modeBounds(moved)
		movedClusters[componentIndex] = cluster
		if rectangleClearance(central, cluster) < 120-1e-7 {
			t.Errorf("linked component %q clears loose bounds by %.9g, want at least 120", component.Signature, rectangleClearance(central, cluster))
		}
	}
	for left := range linked.Components {
		for right := left + 1; right < len(linked.Components); right++ {
			a, b := movedClusters[left], movedClusters[right]
			if rectangleClearance(a, b) < gap-1e-7 {
				t.Errorf("radial components %d/%d clear by %.9g, want configured %g", left, right, rectangleClearance(a, b), gap)
			}
		}
	}
}

func TestCanvasModeLayoutHandlesLinkedOnlyOrphansAndNullGeometry(t *testing.T) {
	tests := []struct {
		name        string
		snapshot    *service.LayoutSnapshot
		mode        string
		wantCount   int
		wantStaged  int
		wantLinked  int
		wantDefault bool
	}{
		{name: "empty graph", snapshot: &service.LayoutSnapshot{}, mode: "edit"},
		{name: "one linked component", snapshot: modeSnapshot(2, []service.RelationshipInfo{{ID: 1, SourceImageID: 1, DerivedImageID: 2}}), mode: "view", wantCount: 2, wantLinked: 2},
		{name: "view hides placed and unplaced loose nodes", snapshot: modeSnapshot(4, []service.RelationshipInfo{{ID: 1, SourceImageID: 1, DerivedImageID: 2}}), mode: "view", wantCount: 2, wantLinked: 2},
		{name: "edit stages placed and unplaced loose nodes", snapshot: modeSnapshot(4, []service.RelationshipInfo{{ID: 1, SourceImageID: 1, DerivedImageID: 2}}), mode: "edit", wantCount: 4, wantStaged: 2, wantLinked: 2},
		{name: "no links view is empty", snapshot: modeSnapshot(3, nil), mode: "view"},
		{name: "no links edit stages every node", snapshot: modeSnapshot(3, nil), mode: "edit", wantCount: 3, wantStaged: 3, wantDefault: true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := layoutCanvasMode(testCase.snapshot, testCase.mode, 900, 120)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != testCase.wantCount {
				t.Fatalf("mode %s layout returned %d boxes, want %d: %#v", testCase.mode, len(got), testCase.wantCount, got)
			}
			if testCase.wantStaged > 0 {
				linked := modeConnectedIDs(testCase.snapshot)
				for _, box := range got {
					if !linked[box.ID] && (box.X == 0 && box.Y == 0) {
						t.Errorf("loose box %q was not staged: %#v", box.ID, box)
					}
				}
			}
			for _, box := range got {
				if box.Width <= 0 || box.Height <= 0 {
					t.Errorf("mode layout returned a non-positive box: %#v", box)
				}
				if testCase.wantDefault && (box.Width != canvasDefaultNodeWidth || box.Height != canvasDefaultNodeHeight) {
					t.Errorf("null geometry size = %gx%g, want Wails card fallback 150×110", box.Width, box.Height)
				}
			}
		})
	}
}

func TestCenteredAndFitViewportMatchWailsCameraContract(t *testing.T) {
	boxes := []chronolayout.Box{
		{ID: "a", X: 10, Y: 20, Width: 100, Height: 60},
		{ID: "b", X: 210, Y: 120, Width: 200, Height: 100},
	}
	viewport := service.Viewport{X: 88, Y: -17, Zoom: 0.65}
	centered, err := centeredViewportForBoxes(boxes, viewport, 1280, 800)
	if err != nil {
		t.Fatal(err)
	}
	wantCenter := service.Viewport{X: 503.5, Y: 322, Zoom: 0.65}
	if centered != wantCenter {
		t.Fatalf("held-zoom center = %#v, want %#v", centered, wantCenter)
	}
	if unchanged, err := centeredViewportForBoxes(nil, viewport, 1280, 800); err != nil || unchanged != viewport {
		t.Fatalf("empty mode center = %#v, err=%v; want unchanged %#v", unchanged, err, viewport)
	}
	fitted, err := fitViewportForBoxes(boxes, 900, 700)
	if err != nil {
		t.Fatal(err)
	}
	if fitted.Zoom != 1.875 || fitted.X != 56.25 || fitted.Y != 125 {
		t.Fatalf("Fit viewport = %#v, want padding-0.2 viewport {x:56.25 y:125 zoom:1.875}", fitted)
	}
	minimum, err := fitViewportForBoxes([]chronolayout.Box{{ID: "huge", Width: 10000, Height: 10000}}, 100, 100)
	if err != nil || minimum.Zoom != 0.05 {
		t.Fatalf("Fit lower zoom clamp = %#v, err=%v; want 0.05", minimum, err)
	}
	maximum, err := fitViewportForBoxes([]chronolayout.Box{{ID: "tiny", Width: 1, Height: 1}}, 1000, 1000)
	if err != nil || maximum.Zoom != 4 {
		t.Fatalf("Fit upper zoom clamp = %#v, err=%v; want 4", maximum, err)
	}
}

func TestCanvasModeLayoutRejectsInvalidBoundsAndGraphInputs(t *testing.T) {
	if _, err := fitViewportForBoxes(nil, 100, 100); err == nil {
		t.Fatal("Fit accepted an empty displayed mode")
	}
	for _, bounds := range [][2]float64{{0, 10}, {10, 0}, {-1, 10}, {math.NaN(), 10}, {10, math.Inf(1)}} {
		if _, err := fitViewportForBoxes([]chronolayout.Box{{ID: "a", Width: 10, Height: 10}}, bounds[0], bounds[1]); err == nil {
			t.Errorf("Fit accepted invalid host bounds %v", bounds)
		}
	}
	if _, err := layoutCanvasMode(nil, "invalid", 800, 120); err == nil {
		t.Fatal("mode layout accepted an invalid target")
	}
}

type modeRect struct{ left, top, right, bottom float64 }

func modeSnapshot(count int, relationships []service.RelationshipInfo) *service.LayoutSnapshot {
	snapshot := &service.LayoutSnapshot{Images: make([]service.LayoutImage, count), Relationships: relationships}
	for index := range snapshot.Images {
		id := int64(index + 1)
		snapshot.Images[index] = service.LayoutImage{ID: id, Geometry: service.GeometryUpdate{ImageID: id}}
	}
	return snapshot
}

func modeConnectedIDs(snapshot *service.LayoutSnapshot) map[string]bool {
	connected := make(map[string]bool)
	for _, edge := range snapshot.Relationships {
		connected[modeImageID(edge.SourceImageID)] = true
		connected[modeImageID(edge.DerivedImageID)] = true
	}
	return connected
}

func modeBoxesByID(boxes []chronolayout.Box) map[string]chronolayout.Box {
	result := make(map[string]chronolayout.Box, len(boxes))
	for _, box := range boxes {
		result[box.ID] = box
	}
	return result
}

func modeBounds(boxes []chronolayout.Box) modeRect {
	result := modeRect{left: math.Inf(1), top: math.Inf(1), right: math.Inf(-1), bottom: math.Inf(-1)}
	for _, box := range boxes {
		result.left = math.Min(result.left, box.X)
		result.top = math.Min(result.top, box.Y)
		result.right = math.Max(result.right, box.X+box.Width)
		result.bottom = math.Max(result.bottom, box.Y+box.Height)
	}
	return result
}

func rectangleClearance(a, b modeRect) float64 {
	return math.Max(math.Max(b.left-a.right, a.left-b.right), math.Max(b.top-a.bottom, a.top-b.bottom))
}

func assertModeClusterPreserved(boxes map[string]chronolayout.Box, components []chronolayout.Component) error {
	for _, component := range components {
		for index, original := range component.Boxes {
			got, ok := boxes[original.ID]
			if !ok {
				return fmt.Errorf("missing component box %q", original.ID)
			}
			if got.Width != original.Width || got.Height != original.Height {
				return fmt.Errorf("component changed box size for %q: %#v versus %#v", original.ID, got, original)
			}
			if index > 0 {
				anchor := component.Boxes[0]
				anchorGot := boxes[anchor.ID]
				if math.Abs((got.X-anchorGot.X)-(original.X-anchor.X)) > 1e-8 ||
					math.Abs((got.Y-anchorGot.Y)-(original.Y-anchor.Y)) > 1e-8 {
					return fmt.Errorf("radial layout did not preserve rigid component %q", component.Signature)
				}
			}
		}
	}
	return nil
}

func modeImageID(id int64) string { return strconv.FormatInt(id, 10) }
