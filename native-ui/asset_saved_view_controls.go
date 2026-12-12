package nativeui

import (
	"slices"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderAssetSavedViews(actions assetSavedViewActions, theme *ui.Theme) {
	s := actions.State
	if s == nil {
		return
	}
	ui.Button("Saved views").Expanded(s.open).OnClick(func() {
		actions.Toggle()
	})
	if !s.open {
		return
	}
	renderAssetSavedViewFields(actions, theme, false)
}

func renderAssetSavedViewFields(actions assetSavedViewActions, theme *ui.Theme, compact bool) {
	s := actions.State
	if s == nil {
		return
	}
	if compact && !s.loaded && !s.busy && s.feedback == "" {
		ui.Current().Post(actions.Load)
	}
	gap := theme.Space(1)
	if compact {
		gap = 8
	}
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Gap(gap)).Children(func() {
		if s.feedback != "" {
			ui.Text(s.feedback).Role(ui.RoleStatus).Style(mygostyle.TextColor(theme.TextMuted))
		}
		if s.busy {
			label := "Updating saved views…"
			if compact && !s.loaded {
				label = "Loading saved views…"
			}
			ui.Text(label).Role(ui.RoleStatus).Style(mygostyle.TextColor(theme.TextMuted))
		}
		if !s.loaded {
			if !s.busy {
				ui.Button("Retry").Label("Retry saved views").OnClick(func() {
					actions.Load()
				})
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
				control.Style(mygostyle.Height(28)).Style(mygostyle.Padding(0, 8)).Style(mygostyle.Radius(4)).Style(mygostyle.FontSize(11), mygostyle.Background(theme.Background))
			}
			return control
		}
		selectView := func() {
			chosen := ui.NewSignal(current)
			control := style(ui.Select(chosen, labels).Label("Saved asset view").Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Disabled(disabled))
			if s.focusPicker {
				s.focusPicker = false
				control.Focus()
			}
			control.OnChange(func() {
				if i := slices.Index(labels, chosen.Get()); i >= offset {
					actions.Apply(views[i-offset])
				} else {
					s.selected, s.name = "", ""
				}
			})
		}
		compactButton := func(label string, disabled bool) ui.Element {
			if !compact {
				return ui.Button(label).Disabled(disabled)
			}
			button := ui.ButtonBase().Label(label).Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.BorderWidth(1), mygostyle.BorderColor(theme.Border)).Disabled(disabled)
			if !disabled {
				button.Style(mygostyle.Hover(mygostyle.Background(theme.Text.Alpha(.03))))
			}
			return button.Children(func() {
				ui.Text(label).Style(mygostyle.FontSize(11), mygostyle.FontWeight(500), mygostyle.TextColor(theme.TextMuted), mygostyle.SingleLine(true))
			})
		}
		deleteView := func() {
			if exists {
				compactButton("Delete", s.busy).Label("Delete saved view").OnClick(func() {
					actions.Delete()
				})
			}
		}
		nameAndSave := func() {
			name := ui.NewSignal(s.name)
			style(ui.TextInput(name).Placeholder("Name this view").Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Label("Saved view name").Disabled(s.busy)).
				OnChange(func() { s.name = name.Get() })
			label := "Save view"
			if exists {
				label = "Save changes"
			}
			compactButton(label, disabled).Disabled(func() bool { return disabled || strings.TrimSpace(name.Get()) == "" }).OnClick(func() {
				actions.Save()
			})
		}
		if compact {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() { selectView(); deleteView() })
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(nameAndSave)
		} else {
			selectView()
			nameAndSave()
			deleteView()
		}
	})
}
