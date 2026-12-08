package nativeui

import (
	"fmt"
	"slices"
	"strconv"

	"loom/internal/service"
	"loom/native-ui/chronolayout"
)

const arrangeCanvasSelected = "auto-arrange-selection"

type canvasSubgraphArrangement struct {
	selected, other []chronolayout.Box
	edges           []chronolayout.Edge
}

func configureCanvasSubgraph(request *canvasEditRequest, boxes []displayedCanvasBox, edges []service.RelationshipInfo) {
	selected := make(map[int64]bool, len(request.before))
	for _, row := range request.before {
		selected[row.ImageID] = true
	}
	group := &canvasSubgraphArrangement{}
	for _, box := range boxes {
		if selected[box.item.ID] {
			group.selected = append(group.selected, box.layoutBox)
		} else {
			group.other = append(group.other, box.layoutBox)
		}
	}
	for _, edge := range edges {
		if !selected[edge.SourceImageID] || !selected[edge.DerivedImageID] {
			continue
		}
		group.edges = append(group.edges, chronolayout.Edge{
			ID: strconv.FormatInt(edge.ID, 10), Source: strconv.FormatInt(edge.SourceImageID, 10),
			Target: strconv.FormatInt(edge.DerivedImageID, 10), PairingOrder: float64(edge.PairingOrder),
		})
	}
	request.arrangeSelection = group
}

func (r *canvasEditRequest) calculateCanvasSubgraph() ([]service.GeometryUpdate, error) {
	group := r.arrangeSelection
	positions, err := chronolayout.ArrangeSubgraph(group.selected, group.other, group.edges)
	if err != nil {
		return nil, err
	}
	after := slices.Clone(r.before)
	for i := range after {
		id := strconv.FormatInt(after[i].ImageID, 10)
		position, ok := positions[id]
		if !ok {
			return nil, fmt.Errorf("missing arranged image %s", id)
		}
		after[i].X, after[i].Y = &position.X, &position.Y
	}
	return after, nil
}
