package nativeui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

// assetImageCard reuses the inspector's selected bitmap. Reading or generating
// previews for the rest of the filtered shelf is not a render-time operation.
func assetImageCard(c *ui.Context, asset service.LibraryRow, selected bool, preview previewPane, theme *ui.Theme) ui.Element {
	kind := "Image"
	if store.IsVideoFile(asset.FilePath) {
		kind = "Video"
	}
	dimensions := "Unknown dimensions"
	if asset.Width > 0 && asset.Height > 0 {
		dimensions = fmt.Sprintf("%d × %d", asset.Width, asset.Height)
	}
	description := kind + ", " + dimensions
	if asset.Placed {
		description += ", on canvas"
	}
	if asset.Missing {
		description += ", missing source"
	}
	border := theme.Border
	if selected {
		border = theme.Accent
		description = "Selected. " + description
	}
	return ui.ButtonBase(c).FillWidth().MinWidth(0).Padding(8).Radius(6).Background(theme.Surface).
		Border(1, border).Clip().Label(assetListItemLabel(asset.ID, asset.FileName)).
		Description(description).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(50, 36).Shrink(0).Radius(4).Background(theme.Background).Clip().Children(func() {
				if !asset.Missing && selected && preview.Status.Kind == previewViewReady && preview.Bitmap != nil {
					ui.Image(c, preview.Bitmap).Fill().Fit(ui.Contain)
					return
				}
				ui.Row(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Text(c, kind).FontSize(10).TextColor(theme.TextMuted)
				})
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, asset.FileName).FillWidth().SingleLine().Ellipsis("…").FontWeight(600).TextColor(theme.Text)
				status, statusColor := dimensions, theme.TextMuted
				if asset.Missing {
					status, statusColor = "Missing source", theme.Danger
				} else if asset.Placed {
					status += " · on canvas"
				}
				ui.Text(c, status).FillWidth().SingleLine().Ellipsis("…").FontSize(11).TextColor(statusColor)
			})
		})
	})
}
