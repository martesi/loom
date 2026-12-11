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
	ui.Column(c).FillWidth().MinWidth(0).Gap(theme.Space(1)).Children(func() {
		if s.feedback != "" {
			ui.Text(c, s.feedback).Role(ui.RoleStatus).TextColor(theme.TextMuted).Wrap()
		}
		if s.busy {
			ui.Text(c, "Updating saved views…").Role(ui.RoleStatus).TextColor(theme.TextMuted)
		}
		if !s.loaded {
			if !s.busy && ui.Button(c, "Retry").Label("Retry saved views").Clicked() {
				actions.Load()
			}
			return
		}
		views := append(slices.Clone(defaultAssetSavedViews), s.views...)
		labels := make([]string, 1, 1+len(views))
		labels[0] = "Choose a view"
		current := labels[0]
		seen := map[string]bool{current: true}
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
		control := ui.Select(c, &current, labels).Label("Saved asset view").Disabled(s.busy)
		if s.focusPicker {
			s.focusPicker = false
			control.Focus()
		}
		if control.Changed() {
			if i := slices.Index(labels, current); i > 0 {
				actions.Apply(views[i-1])
			} else {
				s.selected, s.name = "", ""
			}
		}
		ui.TextInput(c, &s.name).FillWidth().Label("Saved view name").Disabled(s.busy)
		exists := slices.ContainsFunc(s.views, func(view assetSavedView) bool { return view.ID == s.selected })
		label := "Save view"
		if exists {
			label = "Save changes"
		}
		if ui.Button(c, label).Disabled(s.busy || strings.TrimSpace(s.name) == "").Clicked() {
			actions.Save()
		}
		if exists && ui.Button(c, "Delete saved view").Disabled(s.busy).Clicked() {
			actions.Delete()
		}
	})
}
