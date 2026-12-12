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
	// TODO(mygo 1.0): .Gap(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Gap(gap)).Children(func() {
		if s.feedback != "" {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(s.feedback).Role(ui.RoleStatus).Style(mygostyle.TextColor(theme.TextMuted))
		}
		if s.busy {
			label := "Updating saved views…"
			if compact && !s.loaded {
				label = "Loading saved views…"
			}
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(label).Role(ui.RoleStatus).Style(mygostyle.TextColor(theme.TextMuted))
		}
		if !s.loaded {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				control.Style(mygostyle.Height(28)).Style(mygostyle.Padding(0, 8)).Style(mygostyle.Radius(4)).Style(mygostyle.FontSize(11), mygostyle.Background(theme.Background))
			}
			return control
		}
		selectView := func() {
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep current in a *ui.Signal and pass it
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
			// TODO(mygo 1.0): .Border(theme.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			button := ui.ButtonBase().Label(label).Style(mygostyle.Height(28), mygostyle.Padding(0, 8), mygostyle.Radius(4), mygostyle.BorderWidth(1), mygostyle.BorderColor(theme.Border)).Disabled(disabled)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if !disabled {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				button.Style(mygostyle.Hover(mygostyle.Background(theme.Text.Alpha(.03))))
			}
			return button.Children(func() {
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep s.name in a *ui.Signal and pass it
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
