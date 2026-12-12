package nativeui

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderCanvasInspectorFile(s *inspectorState) {
	if len(s.scope.ids) != 1 || len(s.records) != 1 {
		return
	}
	image := s.records[0].image
	relative := repositoryRelativeAssetPath(s.scope.path, image.FilePath)
	panel := ui.Column().Key(image.FilePath).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(5))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	draft := ui.NewSignal(relative)
	panel.Children(func() {
		ui.Text("FILE").Role(ui.RoleHeading).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
		ui.Text(image.FilePath).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.move != nil {
			d.renderInspectorMove(s)
		} else {
			disabled := relative == "" || image.Missing || s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI()
			ui.Row().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
				field := ui.TextInput(draft)
				validTarget := func() (target string, sameDir, enabled bool) {
					target = strings.TrimSpace(draft.Get())
					sameDir = filepath.Dir(filepath.FromSlash(target)) == filepath.Dir(filepath.FromSlash(relative))
					canMove := service.InspectorMoveSupported() && s.records[0].moveIdentity != ""
					return target, sameDir, !disabled && target != "" && target != relative && (sameDir || canMove)
				}
				submit := func() {
					d.runOnUI(func() {
						target, sameDir, enabled := validTarget()
						if !enabled {
							return
						}
						if sameDir {
							d.submitInspectorRenameOnUI(s, image, filepath.Base(filepath.FromSlash(target)))
						} else {
							d.prepareInspectorMoveOnUI(s, target)
						}
					})
				}
				field.OnSubmit(submit).Label("File path").Style(style.MinWidth(0), style.Grow(1)).Disabled(disabled).Ref(&s.moveField)
				inspectorActionButton(s, "Move or rename", false, false).Disabled(func() bool {
					_, _, enabled := validTarget()
					return !enabled
				}).OnClick(submit)
			})
			if !disabled && (s.focusTarget == "rename" || s.focusTarget == "move") {
				if s.docked {
					// TODO(mygo 1.0): c.Resolve(h) is gone: keep the ui.Element itself (.Ref(&el))
					s.moveField.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
				s.moveField.Focus()
				s.focusTarget = ""
			}
		}
		d.renderInspectorShowInFolders(s)
	})
}
