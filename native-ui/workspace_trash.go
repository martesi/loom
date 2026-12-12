package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func renderPendingTrashCleanup(pending int, actions workspaceActions, theme *ui.Theme) {
	if pending == 0 || actions.AssetFolder != nil || actions.AssetStatus != assetStatusTrashed {
		return
	}
	// TODO(mygo 1.0): .TextColor(theme.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Textf("File cleanup pending for %d previously deleted assets.", pending).
		Style(s.FontSize(12), s.TextColor(theme.Danger))
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.Button("Retry previous cleanup").Disabled(actions.RetryTrashCleanup == nil).OnClick(func() {
		if actions.RetryTrashCleanup != nil {
			actions.RetryTrashCleanup()
		}
	})
}

func renderAssetPreviewActions(selected *service.LibraryRow, actions workspaceActions) {
	button := func(label string, run func(), vertical, horizontal s.Alignment) {
		if run == nil {
			return
		}
		control := ui.Button(label)
		if actions.AssetGallery {
			// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
			control.Style(s.Width(s.Fill)).Style(s.MinWidth(0))
		} else {
			// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
			control.Style(s.Position(s.Absolute))
			if vertical == s.Start {
				// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
				control.Style(s.Top(8))
			} else {
				// TODO(mygo 1.0): .Bottom is an attribute now: put s.Bottom(…) in the element's Style, given a signal or a function of the state
				control.Style(s.Bottom(8))
			}
			if horizontal == s.Start {
				// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
				control.Style(s.Left(8))
			} else {
				// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
				control.Style(s.Right(8))
			}
		}
		control.OnClick(func() {
			run()
		})
	}
	button("Edit metadata", actions.OpenInspector, s.Start, s.Start)
	if selected.Trashed {
		button("Permanently delete…", actions.PurgeTrash, s.End, s.Start)
		button("Restore from trash", actions.UpdateTrash, s.End, s.End)
		return
	}
	button("Move to trash", actions.UpdateTrash, s.End, s.End)
}

func renderAssetTrashNotice(selected *service.LibraryRow, theme *ui.Theme) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if selected.Trashed && selected.PurgeTarget == nil {
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Loom cannot verify this Trash file. Review it manually before permanent deletion.").Style(s.TextColor(theme.TextMuted))
	}
}
