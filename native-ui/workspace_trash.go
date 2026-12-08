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
	if actions.OpenInspector != nil {
		edit := ui.Button(c, "Edit metadata").Absolute().Top(8).Left(8)
		if edit.Clicked() {
			actions.OpenInspector()
		}
	}
	if actions.PreviewSelectedAsset != nil && !selected.Trashed {
		open := ui.Button(c, "Open image preview").Absolute().Top(8).Right(8)
		if open.Clicked() {
			actions.PreviewSelectedAsset()
		}
	}
	if actions.PurgeTrash != nil && selected.Trashed {
		if ui.Button(c, "Permanently delete…").Absolute().Bottom(8).Left(8).Clicked() {
			actions.PurgeTrash()
		}
	}
	if actions.UpdateTrash != nil {
		label := "Move to trash"
		if selected.Trashed {
			label = "Restore from trash"
		}
		if ui.Button(c, label).Absolute().Bottom(8).Right(8).Clicked() {
			actions.UpdateTrash()
		}
	}
}

func renderAssetTrashNotice(c *ui.Context, selected *service.LibraryRow, theme *ui.Theme) {
	if selected.Trashed && selected.PurgeTarget == nil {
		ui.Text(c, "Loom cannot verify this Trash file. Review it manually before permanent deletion.").Wrap().TextColor(theme.TextMuted)
	}
}
