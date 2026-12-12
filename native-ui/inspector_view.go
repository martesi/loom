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
	if d.promptLibrary.open && d.promptLibrary.attachment == s {
		return
	}
	if !d.inspectorScopeCurrentOnUI(s.scope) {
		d.closeInspectorOnUI()
		return
	}
	open := ui.NewSignal(true)
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("Inspector")
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		size := c.Size().Get()
		width, height := size.Width, size.Height
		// TODO(mygo 1.0): .Width(max(220, min(525, width-40))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(max(200, min(620, height-40))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(s.scope.ids) == 1 && len(s.records) == 1 {
		ui.Text(s.records[0].image.FileName).Style(style.SingleLine(true)).TruncateMiddle()
	} else {
		ui.Textf("%d selected assets", len(s.scope.ids))
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
	d.renderInspectorMove(s)
	d.renderInspectorShowInFolders(s)
	d.renderInspectorTags(s)
	d.renderInspectorPrompt(s)
}

func (d *Desktop) renderInspectorTags(s *inspectorState) {
	saveDisabled := s.busy || s.confirm || d.arrangeCommandID != 0
	// TODO(mygo 1.0): .FontWeight(inspectorHeadingWeight(s)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(ordered) == 0 {
		ui.Text("No tags").Style(style.TextColor(style.Palette.TextMuted))
	}
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep s.draftTag in a *ui.Signal and pass it
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		draft := ui.NewSignal(s.draftTag)
		field := ui.TextInput(draft)
		var add ui.Element
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.docked {
			const label = "Add to selected assets"
			field.Placeholder("Add tag")
			add = ui.ButtonBase().Label(label).Style(style.Width(152), style.MinWidth(68), style.Height(34), style.Align(style.Center), style.Justify(style.Center), style.Padding(4), style.Radius(4), style.BorderWidth(1), style.BorderColor(style.Palette.
				Border)).Disabled(saveDisabled)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			add.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.03))))
			add.Children(func() { ui.Text(label).Style(style.FontSize(11), style.FontWeight(600)) })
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
			Style(style.Grow(1), style.MinWidth(0)).Label("New tag").Disabled(s.busy || s.confirm).Ref(&s.tagField)
		add.OnClick(submit)
	})
	if !s.busy && s.focusTarget == "tag" {
		if s.docked {
			// TODO(mygo 1.0): c.Resolve(h) is gone: keep the ui.Element itself (.Ref(&el))
			s.tagField.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
		s.tagField.Focus()
		s.focusTarget = ""
	}
}

func (d *Desktop) renderInspectorPrompt(s *inspectorState) {
	// TODO(mygo 1.0): .FontWeight(inspectorHeadingWeight(s)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text("Prompt").Style(style.FontWeight(style.Weight(inspectorHeadingWeight(s))))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(s.records) == 1 {
		reuse := inspectorActionButton(s, "Reuse prompt", s.busy || s.confirm ||
			!d.inspectorPromptReuseReadyOnUI(s), false)
		reuse.OnClick(func() {
			d.runOnUI(func() { d.openPromptLibraryModeOnUI(s) })
		})
		if name := s.records[0].image.PromptName; name != "" {
			ui.Text("Name: " + name)
		}
		if negative := s.records[0].image.PromptNegative; negative != "" {
			ui.Text("Negative: " + negative)
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.mixed {
		ui.Text("Mixed prompts")
	}
	// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep s.draftPrompt in a *ui.Signal and pass it
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	draft := ui.NewSignal(s.draftPrompt)
	dirty := ui.NewSignal(s.dirty)
	editor := ui.TextArea(draft)
	if s.docked {
		placeholder := "No prompt"
		if s.mixed {
			placeholder = "Mixed prompts — edit to replace all"
		}
		editor.Placeholder(placeholder)
	}
	editor.OnChange(func() {
		d.runOnUI(func() {
			s.draftPrompt = draft.Peek()
			s.dirty = true
			dirty.Set(true)
		})
	}).Style(style.Width(style.Fill), style.Height(105)).Label("Prompt text").
		Disabled(s.busy || s.confirm).Ref(&s.promptField)
	if !s.busy && s.focusTarget == "prompt" {
		if s.docked {
			// TODO(mygo 1.0): c.Resolve(h) is gone: keep the ui.Element itself (.Ref(&el))
			s.promptField.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
		s.promptField.Focus()
		s.focusTarget = ""
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.confirm {
		if s.draftPrompt == "" {
			ui.Text("Clear prompts for all selected assets?")
		} else {
			ui.Text("Replace prompts for all selected assets?")
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this handler changes s.confirm, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button("Cancel prompt change").OnClick(func() {
				d.runOnUI(func() { s.confirm = false })
			})
			ui.Button("Confirm prompt save").Disabled(d.arrangeCommandID != 0).OnClick(func() {
				d.runOnUI(func() { d.confirmInspectorPromptOnUI(s) })
			})
		})
		return
	}
	ui.Row().Style(style.Gap(8)).Children(func() {
		inspectorActionButton(s, "Save prompt", false, false).Disabled(func() bool {
			value := draft.Get()
			return s.busy || d.arrangeCommandID != 0 || !dirty.Get() ||
				!slices.ContainsFunc(s.records, func(r inspectorRecord) bool { return r.image.PromptText != value })
		}).OnClick(func() {
			d.runOnUI(func() {
				if len(s.records) > 1 {
					s.confirm = true
				} else {
					d.confirmInspectorPromptOnUI(s)
				}
			})
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.mixed {
			ui.Button("Clear mixed prompts").Disabled(s.busy || d.arrangeCommandID != 0).OnClick(func() {
				d.runOnUI(func() { s.draftPrompt, s.dirty, s.confirm = "", true, true })
			})
		}
	})
}

func inspectorHeadingWeight(s *inspectorState) int {
	if s.docked {
		return 600
	}
	return 650
}

func inspectorActionButton(state *inspectorState, label string, disabled, ghost bool) ui.Element {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !state.docked {
		return ui.Button(label).Disabled(disabled)
	}

	button := ui.ButtonBase().Label(label).Style(style.Height(28), style.Padding(0, 10), style.Radius(4), style.Align(style.Center), style.Justify(style.Center)).Disabled(disabled)
	if !ghost {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		button.Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	button.Style(style.Hover(style.Background(style.Palette.Text.Alpha(.04))))
	return button.Children(func() { ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true)) })
}
