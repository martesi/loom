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
	ui.Textf("File cleanup pending for %d previously deleted assets.", pending).
		Style(s.FontSize(12), s.TextColor(theme.Danger))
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
			control.Style(s.Width(s.Fill)).Style(s.MinWidth(0))
		} else {
			control.Style(s.Position(s.Absolute))
			if vertical == s.Start {
				control.Style(s.Top(8))
			} else {
				control.Style(s.Bottom(8))
			}
			if horizontal == s.Start {
				control.Style(s.Left(8))
			} else {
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
	if selected.Trashed && selected.PurgeTarget == nil {
		ui.Text("Loom cannot verify this Trash file. Review it manually before permanent deletion.").Style(s.TextColor(theme.TextMuted))
	}
}
