package chronolayout

import (
	"errors"
	"math"
	"sort"
)

func translateBoxes(boxes []Box, dx, dy float64) []Box {
	translated := make([]Box, len(boxes))
	for i, box := range boxes {
		box.X += dx
		box.Y += dy
		translated[i] = box
	}
	return translated
}

// StageOrphans packs new unlinked nodes around the mounted Edit geometry.
func StageOrphans(nodes []Node, obstacles []Box, center Point) ([]Box, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	if _, err := validateInput(Input{Nodes: nodes, StagingCenter: &center}); err != nil {
		return nil, err
	}
	nodes = append([]Node(nil), nodes...)
	sortNodes(nodes, func(a, b Node) int { return compareIDs(a.ID, b.ID) })
	staged, err := stageOrphans(nodes, obstacles, center)
	if err != nil {
		return nil, err
	}
	for _, box := range staged {
		if err := validateBoxRange(box); err != nil {
			return nil, err
		}
	}
	return staged, nil
}

func stageOrphans(nodes []Node, obstacles []Box, center Point) ([]Box, error) {
	if len(nodes) == 0 {
		return []Box{}, nil
	}
	columns := int(math.Ceil(math.Sqrt(float64(len(nodes)))))
	rows := int(math.Ceil(float64(len(nodes)) / float64(columns)))
	widths, heights := make([]float64, columns), make([]float64, rows)
	for i, node := range nodes {
		column, row := i%columns, i/columns
		widths[column] = math.Max(widths[column], node.Width)
		heights[row] = math.Max(heights[row], node.Height)
	}
	xs, ys := cumulativeOffsets(widths), cumulativeOffsets(heights)
	width := xs[columns-1] + widths[columns-1]
	height := ys[rows-1] + heights[rows-1]
	origin := Point{X: center.X - width/2, Y: center.Y - height/2}
	rect := Box{X: origin.X, Y: origin.Y, Width: width, Height: height}
	choices := []Box{
		clearObstacles(rect, obstacles, "up"),
		clearObstacles(rect, obstacles, "down"),
		clearObstacles(rect, obstacles, "left"),
		clearObstacles(rect, obstacles, "right"),
	}
	for _, choice := range choices {
		if !finite(choice.X) || !finite(choice.Y) {
			return nil, errStagingPosition
		}
	}
	sort.SliceStable(choices, func(i, j int) bool {
		di := math.Hypot(choices[i].X-origin.X, choices[i].Y-origin.Y)
		dj := math.Hypot(choices[j].X-origin.X, choices[j].Y-origin.Y)
		return di < dj
	})
	selected := choices[0]
	staged := make([]Box, len(nodes))
	for i, node := range nodes {
		staged[i] = Box{
			ID: node.ID, Width: node.Width, Height: node.Height,
			X: selected.X + xs[i%columns], Y: selected.Y + ys[i/columns],
		}
	}
	return staged, nil
}

func cumulativeOffsets(sizes []float64) []float64 {
	offsets := make([]float64, len(sizes))
	for i := 1; i < len(sizes); i++ {
		offsets[i] = offsets[i-1] + sizes[i-1] + gridGap
	}
	return offsets
}

func clearObstacles(rect Box, obstacles []Box, direction string) Box {
	result := rect
	vertical := direction == "up" || direction == "down"
	forward := direction == "down" || direction == "right"
	relevant := make([]Box, 0, len(obstacles))
	for _, box := range obstacles {
		if vertical {
			if rect.X < box.X+box.Width+gridGap && rect.X+rect.Width+gridGap > box.X {
				relevant = append(relevant, box)
			}
		} else if rect.Y < box.Y+box.Height+gridGap && rect.Y+rect.Height+gridGap > box.Y {
			relevant = append(relevant, box)
		}
	}
	sort.SliceStable(relevant, func(i, j int) bool {
		axisI, sizeI := relevant[i].X, relevant[i].Width
		axisJ, sizeJ := relevant[j].X, relevant[j].Width
		if vertical {
			axisI, sizeI = relevant[i].Y, relevant[i].Height
			axisJ, sizeJ = relevant[j].Y, relevant[j].Height
		}
		if forward {
			return axisI < axisJ
		}
		return axisJ+sizeJ-gridGap > axisI+sizeI-gridGap
	})
	for _, box := range relevant {
		axis, size := result.X, result.Width
		obstacleAxis, obstacleSize := box.X, box.Width
		if vertical {
			axis, size = result.Y, result.Height
			obstacleAxis, obstacleSize = box.Y, box.Height
		}
		if axis >= obstacleAxis+obstacleSize+gridGap || axis+size+gridGap <= obstacleAxis {
			continue
		}
		position := obstacleAxis + obstacleSize + gridGap
		if !forward {
			position = precedingBoundary(obstacleAxis, size)
		}
		if !finite(position) {
			return Box{X: math.NaN(), Y: math.NaN()}
		}
		if vertical {
			result.Y = position
		} else {
			result.X = position
		}
	}
	return result
}

func precedingBoundary(boundary, size float64) float64 {
	position := boundary - size - gridGap
	adjustment := math.Nextafter(1, 2) - 1
	adjustment *= math.Max(1, math.Max(math.Abs(boundary), size))
	for position+size+gridGap > boundary {
		position -= adjustment
		adjustment *= 2
		if !finite(position) {
			return math.NaN()
		}
	}
	return position
}

var errStagingPosition = errors.New("staging position exceeds finite coordinates")
