package nativeui

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderCanvasInspectorFile(c *ui.Context, s *inspectorState) {
	if len(s.scope.ids) != 1 || len(s.records) != 1 {
		return
	}
	image := s.records[0].image
	relative := repositoryRelativeAssetPath(s.scope.path, image.FilePath)
	panel := ui.Column(c.Key(image.FilePath)).FillWidth().MinWidth(0).Gap(5)
	draft := ui.Local(panel, "inspector-file-path", func() string { return relative })
	panel.Children(func() {
		ui.Text(c, "FILE").Role(ui.RoleHeading).FontSize(11).FontWeight(600).TextColor(c.Theme().TextMuted)
		ui.Text(c, image.FilePath).FontSize(11).TextColor(c.Theme().TextMuted).Wrap()
		if s.move != nil {
			d.renderInspectorMove(c, s)
		} else {
			disabled := relative == "" || image.Missing || s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI()
			ui.Row(c).FillWidth().Gap(5).Children(func() {
				field := ui.TextInput(c, draft).Label("File path").MinWidth(0).Grow(1).Disabled(disabled).Bind(&s.moveField)
				target := strings.TrimSpace(*draft)
				sameDir := filepath.Dir(filepath.FromSlash(target)) == filepath.Dir(filepath.FromSlash(relative))
				canMove := service.InspectorMoveSupported() && s.records[0].moveIdentity != ""
				enabled := !disabled && target != "" && target != relative && (sameDir || canMove)
				action := inspectorActionButton(c, s, "Move or rename", !enabled, false)
				if enabled && (action.Clicked() || field.Submitted()) {
					if sameDir {
						d.submitInspectorRenameOnUI(s, image, filepath.Base(filepath.FromSlash(target)))
					} else {
						d.prepareInspectorMoveOnUI(s, target)
					}
				}
			})
			if !disabled && (s.focusTarget == "rename" || s.focusTarget == "move") {
				if s.docked {
					c.Resolve(s.moveField).ScrollIntoView()
				}
				s.moveField.Focus(c)
				s.focusTarget = ""
			}
		}
		d.renderInspectorShowInFolders(c, s)
	})
}
