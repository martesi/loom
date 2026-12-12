package nativeui

import (
	"fmt"
	"sort"

	s "github.com/egoist/mygo/style"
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

func renderRelationshipPanel(data *WorkspaceData, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
		// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Relationships · last loaded snapshot").Style(s.FontWeight(600), s.TextColor(theme.Text))
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Read-only relationships. This preview cannot edit links or placement.").Style(s.FontSize(11), s.TextColor(theme.TextMuted))
		renderRelationshipDirection(data, data.relations.sources[selectedID], true, actions, theme)
		renderRelationshipDirection(data, data.relations.derived[selectedID], false, actions, theme)
	})
}

func renderRelationshipDirection(data *WorkspaceData, relations []service.RelationshipInfo, sources bool, actions workspaceActions, theme *ui.Theme) {
	title := "Derived"
	if sources {
		title = "Sources"
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(s.FontWeight(600), s.TextColor(theme.Text))
		if len(relations) == 0 {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("None").Style(s.FontSize(12), s.TextColor(theme.TextMuted))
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
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state == "archived" || state == "trashed" || state == "unavailable" || actions.NavigateAsset == nil {
				if actions.NavigateAsset == nil && state == "" {
					label += " · navigation unavailable"
				}
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(theme.TextMuted))
				continue
			}
			button := ui.ButtonBase().Style(s.Width(s.Fill)).Label(relationshipActionName(label))
			button.Children(func() {
				// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(label).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(theme.Text))
			})
			button.OnClick(func() {
				actions.NavigateAsset(endpointID)
			})
		}
		if len(relations) > shown {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("Showing %d of %d relationships; %d not shown.", shown, len(relations), len(relations)-shown).
				Style(s.FontSize(11), s.TextColor(theme.TextMuted))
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
