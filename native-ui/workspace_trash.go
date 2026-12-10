package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func renderPendingTrashCleanup(c *ui.Context, pending int, actions workspaceActions, theme *ui.Theme) {
	if pending == 0 || actions.AssetFolder != nil || actions.AssetStatus != assetStatusTrashed {
		return
	}
	ui.Textf(c, "File cleanup pending for %d previously deleted assets.", pending).
		FontSize(12).TextColor(theme.Danger).Wrap()
	if ui.Button(c, "Retry previous cleanup").Disabled(actions.RetryTrashCleanup == nil).Clicked() &&
		actions.RetryTrashCleanup != nil {
		actions.RetryTrashCleanup()
	}
}

func renderAssetPreviewActions(c *ui.Context, selected *service.LibraryRow, actions workspaceActions) {
	button := func(label string, run func(), vertical, horizontal ui.Align) {
		if run == nil {
			return
		}
		control := ui.Button(c, label)
		if actions.AssetGallery {
			control.FillWidth().MinWidth(0)
		} else {
			control.Absolute()
			if vertical == ui.Start {
				control.Top(8)
			} else {
				control.Bottom(8)
			}
			if horizontal == ui.Start {
				control.Left(8)
			} else {
				control.Right(8)
			}
		}
		if control.Clicked() {
			run()
		}
	}
	button("Edit metadata", actions.OpenInspector, ui.Start, ui.Start)
	if selected.Trashed {
		button("Permanently delete…", actions.PurgeTrash, ui.End, ui.Start)
		button("Restore from trash", actions.UpdateTrash, ui.End, ui.End)
		return
	}
	button("Open image preview", actions.PreviewSelectedAsset, ui.Start, ui.End)
	button("Move to trash", actions.UpdateTrash, ui.End, ui.End)
}

func renderAssetTrashNotice(c *ui.Context, selected *service.LibraryRow, theme *ui.Theme) {
	if selected.Trashed && selected.PurgeTarget == nil {
		ui.Text(c, "Loom cannot verify this Trash file. Review it manually before permanent deletion.").Wrap().TextColor(theme.TextMuted)
	}
}
