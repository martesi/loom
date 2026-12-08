package nativeui

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const relationshipPanelLimit = 20

type relationshipIndex struct {
	sources   map[int64][]service.RelationshipInfo
	derived   map[int64][]service.RelationshipInfo
	endpoints map[int64]service.ImageInfo
	active    map[int64]service.LibraryRow
}

func buildRelationshipIndex(canvas *service.CanvasData, assets []service.LibraryRow) relationshipIndex {
	index := relationshipIndex{
		sources:   make(map[int64][]service.RelationshipInfo),
		derived:   make(map[int64][]service.RelationshipInfo),
		endpoints: make(map[int64]service.ImageInfo),
		active:    make(map[int64]service.LibraryRow, len(assets)),
	}
	for _, asset := range assets {
		if _, exists := index.active[asset.ID]; !exists {
			index.active[asset.ID] = asset
		}
	}
	if canvas == nil {
		return index
	}
	for _, endpoint := range canvas.Images {
		if _, exists := index.endpoints[endpoint.ID]; !exists {
			index.endpoints[endpoint.ID] = endpoint
		}
	}
	for _, relation := range canvas.Relationships {
		index.sources[relation.DerivedImageID] = append(index.sources[relation.DerivedImageID], relation)
		index.derived[relation.SourceImageID] = append(index.derived[relation.SourceImageID], relation)
	}
	less := func(items []service.RelationshipInfo) {
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].PairingOrder != items[j].PairingOrder {
				return items[i].PairingOrder < items[j].PairingOrder
			}
			return items[i].ID < items[j].ID
		})
	}
	for _, relations := range index.sources {
		less(relations)
	}
	for _, relations := range index.derived {
		less(relations)
	}
	return index
}

func renderRelationshipPanel(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
		ui.Text(c, "Relationships · last loaded snapshot").FontWeight(600).TextColor(theme.Text)
		ui.Text(c, "Read-only relationships. This preview cannot edit links or placement.").FontSize(11).TextColor(theme.TextMuted)
		renderRelationshipDirection(c, data, data.relations.sources[selectedID], true, actions, theme)
		renderRelationshipDirection(c, data, data.relations.derived[selectedID], false, actions, theme)
	})
}

func renderRelationshipDirection(c *ui.Context, data *WorkspaceData, relations []service.RelationshipInfo, sources bool, actions workspaceActions, theme *ui.Theme) {
	title := "Derived"
	if sources {
		title = "Sources"
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, title).FontWeight(600).TextColor(theme.Text)
		if len(relations) == 0 {
			ui.Text(c, "None").FontSize(12).TextColor(theme.TextMuted)
			return
		}
		shown := min(len(relations), relationshipPanelLimit)
		for _, relation := range relations[:shown] {
			endpointID := relation.DerivedImageID
			if sources {
				endpointID = relation.SourceImageID
			}
			name, state := relationshipEndpoint(data, endpointID)
			label := fmt.Sprintf("%s · %d", name, endpointID)
			if state != "" {
				label += " · " + state
			}
			if state == "archived" || state == "trashed" || state == "unavailable" || actions.NavigateAsset == nil {
				if actions.NavigateAsset == nil && state == "" {
					label += " · navigation unavailable"
				}
				ui.Text(c, label).FillWidth().SingleLine().Ellipsis("…").FontSize(12).TextColor(theme.TextMuted)
				continue
			}
			button := ui.ButtonBase(c).FillWidth().Label(relationshipActionName(label))
			button.Children(func() {
				ui.Text(c, label).FillWidth().SingleLine().Ellipsis("…").FontSize(12).TextColor(theme.Text)
			})
			if button.Clicked() {
				actions.NavigateAsset(endpointID)
			}
		}
		if len(relations) > shown {
			ui.Textf(c, "Showing %d of %d relationships; %d not shown.", shown, len(relations), len(relations)-shown).
				FontSize(11).TextColor(theme.TextMuted)
		}
	})
}

func relationshipActionName(endpoint string) string {
	return "Go to related asset: " + endpoint
}

func relationshipEndpoint(data *WorkspaceData, id int64) (string, string) {
	image, exists := data.relations.endpoints[id]
	if !exists {
		return "Missing endpoint", "unavailable"
	}
	if image.Trashed {
		return image.FileName, "trashed"
	}
	if image.Archived {
		return image.FileName, "archived"
	}
	if _, active := data.relations.active[id]; !active {
		return image.FileName, "unavailable"
	}
	if image.Missing {
		return image.FileName, "missing file"
	}
	return image.FileName, ""
}
