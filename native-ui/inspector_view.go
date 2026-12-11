package nativeui

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderInspector(c *ui.Context) {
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
	open := true
	modal := ui.Modal(c, &open, func() {
		width, height := c.Size()
		ui.Column(c).Width(max(220, min(525, width-40))).Height(max(200, min(620, height-40))).Padding(16).Gap(10).
			Background(c.Theme().Surface).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Inspector").FontWeight(650)
				ui.Spacer(c).Grow(1)
				if ui.Button(c, "Close Inspector").Disabled(s.busy).Clicked() {
					open = false
				}
			})
			d.renderInspectorFields(c, s)
		})
	})
	modal.Label("Inspector")
	if (modal.Dismissed() || !open) && (!s.busy || len(s.records) == 0) {
		d.closeInspectorOnUI()
		d.pageFocus.Focus(c)
	}
}

func (d *Desktop) renderInspectorFields(c *ui.Context, s *inspectorState) {
	if len(s.scope.ids) == 1 && len(s.records) == 1 {
		ui.Text(c, s.records[0].image.FileName).SingleLine().TruncateMiddle()
	} else {
		ui.Textf(c, "%d selected assets", len(s.scope.ids))
	}
	if s.busy {
		ui.Text(c, "Working…")
	} else if s.message != "" {
		ui.Text(c, s.message).Wrap()
	}
	if len(s.records) == 0 {
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			d.renderInspectorEdits(c, s)
		})
	})
}

func (d *Desktop) renderInspectorEdits(c *ui.Context, s *inspectorState) {
	d.renderInspectorRename(c, s)
	d.renderInspectorMove(c, s)
	d.renderInspectorShowInFolders(c, s)
	d.renderInspectorTags(c, s)
	d.renderInspectorPrompt(c, s)
}

func (d *Desktop) renderInspectorTags(c *ui.Context, s *inspectorState) {
	saveDisabled := s.busy || s.confirm || d.arrangeCommandID != 0
	ui.Text(c, "Tags").FontWeight(650)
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
		ui.Text(c, "No tags").TextColor(c.Theme().TextMuted)
	}
	for _, tag := range ordered {
		ui.Row(c.Key(tag.ID)).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if s.docked {
				if counts[tag.ID] == len(s.records) {
					ui.Text(c, tag.Name+" — All selected assets").Grow(1).Wrap()
				} else {
					ui.Textf(c, "%s — %d of %d assets", tag.Name, counts[tag.ID], len(s.records)).Grow(1).Wrap()
				}
				return
			}
			ui.Textf(c, "%s · %d of %d", tag.Name, counts[tag.ID], len(s.records)).Grow(1).Wrap()
			if ui.Button(c, "Remove").Label("Remove tag " + tag.Name).Disabled(saveDisabled).Clicked() {
				d.runInspectorWorkOnUI(s, inspectorEdit{removeTag: tag.ID})
			}
		})
	}
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		field := ui.TextInput(c, &s.draftTag).Grow(1).MinWidth(0).Label("New tag").Disabled(s.busy || s.confirm).Bind(&s.tagField)
		var add ui.Element
		if s.docked {
			const label = "Add to selected assets"
			field.Placeholder("Add tag")
			add = ui.ButtonBase(c).Label(label).Width(104).MinWidth(68).Height(34).Center().
				Padding(4).Radius(4).Border(1, c.Theme().Border).Disabled(saveDisabled)
			add.Children(func() { ui.Text(c, label).FontSize(11).Wrap() })
		} else {
			add = ui.Button(c, "Add tag").Disabled(saveDisabled)
		}
		if !saveDisabled && (field.Submitted() || add.Clicked()) {
			d.submitInspectorTagOnUI(s)
		}
	})
	if !s.busy && s.focusTarget == "tag" {
		if s.docked {
			c.Resolve(s.tagField).ScrollIntoView()
		}
		s.tagField.Focus(c)
		s.focusTarget = ""
	}
}

func (d *Desktop) renderInspectorPrompt(c *ui.Context, s *inspectorState) {
	ui.Text(c, "Prompt").FontWeight(650)
	if len(s.records) == 1 {
		reuse := ui.Button(c, "Reuse prompt").Disabled(s.busy || s.confirm ||
			!d.inspectorPromptReuseReadyOnUI(s))
		if reuse.Clicked() {
			d.openPromptLibraryModeOnUI(s)
		}
		if name := s.records[0].image.PromptName; name != "" {
			ui.Text(c, "Name: "+name).Wrap()
		}
		if negative := s.records[0].image.PromptNegative; negative != "" {
			ui.Text(c, "Negative: "+negative).Wrap()
		}
	}
	if s.mixed {
		ui.Text(c, "Mixed prompts").Wrap()
	}
	editor := ui.TextArea(c, &s.draftPrompt).FillWidth().Height(105).Label("Prompt text").
		Disabled(s.busy || s.confirm).Bind(&s.promptField)
	if s.docked {
		placeholder := "No prompt"
		if s.mixed {
			placeholder = "Mixed prompts — edit to replace all"
		}
		editor.Placeholder(placeholder)
	}
	if editor.Changed() {
		s.dirty = true
	}
	if !s.busy && s.focusTarget == "prompt" {
		if s.docked {
			c.Resolve(s.promptField).ScrollIntoView()
		}
		s.promptField.Focus(c)
		s.focusTarget = ""
	}
	if s.confirm {
		if s.draftPrompt == "" {
			ui.Text(c, "Clear prompts for all selected assets?").Wrap()
		} else {
			ui.Text(c, "Replace prompts for all selected assets?").Wrap()
		}
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "Cancel prompt change").Clicked() {
				s.confirm = false
			}
			if ui.Button(c, "Confirm prompt save").Disabled(d.arrangeCommandID != 0).Clicked() {
				d.confirmInspectorPromptOnUI(s)
			}
		})
		return
	}
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, "Save prompt").Disabled(s.busy || d.arrangeCommandID != 0 || !s.dirty || !s.promptChanged()).Clicked() {
			if len(s.records) > 1 {
				s.confirm = true
			} else {
				d.confirmInspectorPromptOnUI(s)
			}
		}
		if s.mixed && ui.Button(c, "Clear mixed prompts").Disabled(s.busy || d.arrangeCommandID != 0).Clicked() {
			s.draftPrompt = ""
			s.dirty, s.confirm = true, true
		}
	})
}
