package nativeui

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func renderAssetSavedViews(c *ui.Context, actions assetSavedViewActions, theme *ui.Theme) {
	s := actions.State
	if s == nil {
		return
	}
	if ui.Button(c, "Saved views").Expanded(s.open).Clicked() {
		actions.Toggle()
	}
	if !s.open {
		return
	}
	renderAssetSavedViewFields(c, actions, theme, false)
}

func renderAssetSavedViewFields(c *ui.Context, actions assetSavedViewActions, theme *ui.Theme, compact bool) {
	s := actions.State
	if s == nil {
		return
	}
	if compact && !s.loaded && !s.busy && s.feedback == "" {
		actions.Load()
	}
	gap := theme.Space(1)
	if compact {
		gap = 8
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(gap).Children(func() {
		if s.feedback != "" {
			ui.Text(c, s.feedback).Role(ui.RoleStatus).TextColor(theme.TextMuted).Wrap()
		}
		if s.busy {
			label := "Updating saved views…"
			if compact && !s.loaded {
				label = "Loading saved views…"
			}
			ui.Text(c, label).Role(ui.RoleStatus).TextColor(theme.TextMuted)
		}
		if !s.loaded {
			if !s.busy && ui.Button(c, "Retry").Label("Retry saved views").Clicked() {
				actions.Load()
			}
			if !compact {
				return
			}
		}
		views := append(slices.Clone(defaultAssetSavedViews), s.views...)
		labels := make([]string, 0, 1+len(views))
		current := views[0].Name
		offset := 0
		seen := make(map[string]bool, len(views)+1)
		if !compact {
			current, offset = "Choose a view", 1
			labels = append(labels, current)
			seen[current] = true
		}
		disabled := s.busy || !s.loaded
		for _, view := range views {
			label := view.Name
			for seen[label] {
				label += " (saved)"
			}
			seen[label] = true
			labels = append(labels, label)
			if view.ID == s.selected {
				current = label
			}
		}
		exists := slices.ContainsFunc(s.views, func(view assetSavedView) bool { return view.ID == s.selected })
		style := func(control ui.Element) ui.Element {
			if compact {
				control.Height(28).Padding(0, 8).Radius(4).FontSize(11).Background(theme.Background)
			}
			return control
		}
		selectView := func() {
			control := style(ui.Select(c, &current, labels).Label("Saved asset view").Grow(1).MinWidth(0).Disabled(disabled))
			if s.focusPicker {
				s.focusPicker = false
				control.Focus()
			}
			if control.Changed() {
				if i := slices.Index(labels, current); i >= offset {
					actions.Apply(views[i-offset])
				} else {
					s.selected, s.name = "", ""
				}
			}
		}
		deleteView := func() {
			if exists && style(ui.Button(c, "Delete").Label("Delete saved view").Disabled(s.busy)).Clicked() {
				actions.Delete()
			}
		}
		nameAndSave := func() {
			style(ui.TextInput(c, &s.name).Grow(1).MinWidth(0).Label("Saved view name").Placeholder("Name this view").Disabled(s.busy))
			label := "Save view"
			if exists {
				label = "Save changes"
			}
			if style(ui.Button(c, label).Disabled(disabled || strings.TrimSpace(s.name) == "")).Clicked() {
				actions.Save()
			}
		}
		if compact {
			ui.Row(c).FillWidth().Gap(6).Children(func() { selectView(); deleteView() })
			ui.Row(c).FillWidth().Gap(6).Children(nameAndSave)
		} else {
			selectView()
			nameAndSave()
			deleteView()
		}
	})
}
