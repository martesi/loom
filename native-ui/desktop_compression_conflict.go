package nativeui

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type assetCompressionForm struct {
	locked   bool
	conflict string
}

func (s *assetCompressionDialog) cancelCopyPlanning() {
	if s.planCancel != nil {
		s.planCancel()
		s.planCancel = nil
	}
}

func (s *assetCompressionDialog) conflictName() string {
	if s.plans != nil && s.conflict < len(s.plans) && s.plans[s.conflict].Exists {
		return s.plans[s.conflict].Name
	}
	return ""
}

func (d *Desktop) advanceCompressionCopyConflictOnUI(s *assetCompressionDialog) {
	for s.conflict < len(s.plans) {
		if s.plans[s.conflict].Exists {
			action := service.ParseCompressionCopyAction(string(s.options.copyAction))
			if s.remember != "" {
				action = s.remember
			}
			if action == service.CompressionAsk {
				return
			}
			s.actions[s.conflict] = action
		}
		s.conflict++
	}
	rows := s.currentRows(d)
	if !slices.EqualFunc(rows, s.rows, sameCompressionSource) {
		s.plans, s.actions, s.remember = nil, nil, ""
		s.notice = "The selected files changed. Select them again."
		return
	}
	if !d.assetLifecycleReadyOnUI() {
		s.plans, s.actions, s.remember = nil, nil, ""
		s.notice = "The repository is busy. Try again."
		return
	}
	d.submitAssetCompressionBatchOnUI(s, rows)
}

func (d *Desktop) renderCompressionCopyConflict(s *assetCompressionDialog, name string) {
	ui.Text("File already exists").Role(ui.RoleHeading).Style(style.FontSize(14), style.FontWeight(650))
	ui.Text(name).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
	ui.Text("Skip applies only to this run. Replace changes the destination copy, never the selected original.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
	remember := ui.NewSignal(false)
	ui.Checkbox(remember, "Don’t ask again")
	canReplace := s.plans[s.conflict].CanReplace
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Justify(style.End)).Children(func() {
		ui.Button("Cancel").Label("Cancel compression conflict").Style(style.Height(32)).OnClick(func() {
			d.runOnUI(func() {
				if d.assetCompression == s && s.conflictName() == name {
					s.plans, s.actions, s.remember = nil, nil, ""
				}
			})
		})
		for _, choice := range []struct {
			label  string
			action service.CompressionCopyAction
		}{{"Skip", service.CompressionSkip}, {"Replace", service.CompressionReplace}, {"Keep both", service.CompressionKeepBoth}} {
			button := ui.Button(choice.label).Label(choice.label).Style(style.Height(32)).Disabled(choice.action == service.CompressionReplace && !canReplace)
			switch choice.action {
			case service.CompressionReplace:
				button.Style(style.TextColor(style.Palette.Danger))
			case service.CompressionKeepBoth:
				button.Style(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))
			}
			button.OnClick(func() {
				d.runOnUI(func() {
					if d.assetCompression != s || !s.current(d) || s.conflictName() != name {
						return
					}
					s.actions[s.conflict] = choice.action
					if choice.action != service.CompressionSkip && remember.Peek() {
						s.remember = choice.action
					}
					s.conflict++
					d.advanceCompressionCopyConflictOnUI(s)
				})
			})
		}
	})
}
