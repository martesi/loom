package nativeui

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderInspector(inspector func() *desktopInspectorSnapshot) {
	c := ui.Current()
	s := d.inspector
	if s == nil || s.docked {
		return
	}
	if !d.inspectorScopeCurrentOnUI(s.scope) {
		d.closeInspectorOnUI()
		return
	}
	open := ui.NewSignal(true)
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("Inspector")
		size := c.Size().Get()
		width, height := size.Width, size.Height
		ui.Column().Style(style.Width(max(220, min(525, width-40))), style.Height(max(200, min(620, height-40))), style.Padding(16), style.Gap(10), style.Background(style.Palette.
			Surface)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				ui.Text("Inspector").Style(style.FontWeight(650))
				ui.Spacer().Style(style.Grow(1))
				ui.Button("Close Inspector").Disabled(func() bool {
					if inspector != nil {
						return inspector().busy
					}
					return s.busy
				}).OnClick(func() {
					open.Set(false)
				})
			})
			if inspector == nil {
				d.renderInspectorFields(s)
			} else {
				ui.DynamicOn(inspector, func(snapshot *desktopInspectorSnapshot) {
					if snapshot.owner == s {
						d.renderInspectorFields(s)
					}
				})
			}
		})
	})
	d.watchDialogClose(open, func() bool { return !s.busy || len(s.records) == 0 }, func() {
		if d.inspector == s {
			d.closeInspectorOnUI()
			d.pageFocus.Focus()
		}
	})
}

func (d *Desktop) renderInspectorFields(s *inspectorState) {
	if len(s.scope.ids) == 1 && len(s.records) == 1 {
		ui.Text(s.records[0].image.FileName).Style(style.SingleLine(true)).TruncateMiddle()
	} else {
		ui.Textf("%d selected assets", len(s.scope.ids))
	}
	if s.busy {
		ui.Text("Working…")
	} else if s.message != "" {
		ui.Text(s.message)
	}
	if len(s.records) == 0 {
		return
	}
	ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			d.renderInspectorEdits(s)
		})
	})
}

func (d *Desktop) renderInspectorEdits(s *inspectorState) {
	d.renderInspectorRename(s)
	if extendedWorkspace {
		d.renderInspectorMove(s)
	}
	d.renderInspectorShowInFolders(s)
	d.renderInspectorTags(s)
}

func (d *Desktop) renderInspectorTags(s *inspectorState) {
	saveDisabled := s.busy || d.arrangeCommandID != 0 || d.modeCommandID != 0
	ui.Text("Tags").Style(style.FontWeight(style.Weight(inspectorHeadingWeight(s))))
	tags := make(map[int64]service.TagInfo)
	counts := make(map[int64]int)
	for _, record := range s.records {
		for _, tag := range record.tags {
			tags[tag.ID] = tag
			counts[tag.ID]++
		}
	}
	ordered := make([]service.TagInfo, 0, len(tags))
	for _, tag := range tags {
		ordered = append(ordered, tag)
	}
	slices.SortFunc(ordered, func(a, b service.TagInfo) int { return cmp.Compare(a.Name, b.Name) })
	if len(ordered) == 0 {
		ui.Text("No tags").Style(style.TextColor(style.Palette.TextMuted))
	}
	for _, tag := range ordered {
		ui.Row().Key(tag.ID).Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			if s.docked {
				if counts[tag.ID] == len(s.records) {
					ui.Text(tag.Name + " — All selected assets").Style(style.Grow(1))
				} else {
					ui.Textf("%s — %d of %d assets", tag.Name, counts[tag.ID], len(s.records)).Style(style.Grow(1))
				}
				return
			}
			ui.Textf("%s · %d of %d", tag.Name, counts[tag.ID], len(s.records)).Style(style.Grow(1))
			ui.Button("Remove").Label("Remove tag " + tag.Name).Disabled(saveDisabled).OnClick(func() {
				d.runOnUI(func() { d.runInspectorWorkOnUI(s, inspectorEdit{removeTag: tag.ID}) })
			})
		})
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		draft := ui.NewSignal(s.draftTag)
		field := ui.TextInput(draft)
		var add ui.Element
		if s.docked {
			const label = "Add to selected assets"
			field.Placeholder("Add tag")
			add = ui.ButtonBase().Label(label).Style(style.MinWidth(68), style.Height(32), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 12),
				style.Radius(4), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Disabled(saveDisabled)
			add.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.03))))
			add.Children(func() { ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true)) })
		} else {
			add = ui.Button("Add tag").Disabled(saveDisabled)
		}
		submit := func() {
			d.runOnUI(func() {
				if !saveDisabled {
					d.submitInspectorTagOnUI(s)
					draft.Set(s.draftTag)
				}
			})
		}
		field.OnChange(func() { d.runOnUI(func() { s.draftTag = draft.Peek() }) }).OnSubmit(submit).
			Style(style.Grow(1), style.MinWidth(0)).Label("New tag").Disabled(s.busy).Ref(&s.tagField)
		add.OnClick(submit)
	})
	if !s.busy && s.focusTarget == "tag" {
		if s.docked {
			s.tagField.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
		s.tagField.Focus()
		s.focusTarget = ""
	}
}

func inspectorHeadingWeight(s *inspectorState) int {
	if s.docked {
		return 600
	}
	return 650
}

func inspectorActionButton(state *inspectorState, label string, disabled, ghost bool) ui.Element {
	if !state.docked {
		return ui.Button(label).Disabled(disabled)
	}

	button := ui.ButtonBase().Label(label).Style(style.Height(28), style.Padding(0, 10), style.Radius(4), style.Align(style.Center), style.Justify(style.Center)).Disabled(disabled)
	if !ghost {
		button.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	}
	button.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.04))))
	return button.Children(func() { ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true)) })
}
