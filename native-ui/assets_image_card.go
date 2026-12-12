package nativeui

import (
	"fmt"
	"iter"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

// assetImageCard reuses the inspector's selected bitmap; other rows use cached posters.
func assetImageCard(c *ui.Context, asset service.LibraryRow, selected bool, preview previewPane, poster *ui.Bitmap, observe func(*ui.Painter, ui.Rect), theme *ui.Theme, gallery bool, options assetGalleryOptions, drawer bool) ui.Element {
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
	row := ui.ButtonBase(c.Key(asset.ID)).FillWidth().MinWidth(0).Clip().Label(assetListItemLabel(asset.ID, asset.FileName)).
		Description(description)
	if drawer && !gallery {
		row.Padding(6, 0)
		if selected {
			row.Background(theme.Selection)
		} else if row.Hovered() {
			row.Background(ui.RGBA(0, 0, 0, 0.03))
		}
	} else if drawer {
		row.Radius(6).Background(theme.Surface).Border(1, border)
	} else {
		row.Padding(theme.Space(2)).Radius(6).Background(theme.Surface).Border(1, border)
	}
	return row.Children(func() {
		var body ui.Element
		if gallery {
			body = ui.Column(c)
		} else {
			body = ui.Row(c).AlignItems(ui.Center)
		}
		gap := theme.Space(2)
		if drawer && gallery {
			gap = 0
		}
		body.FillWidth().MinWidth(0).Gap(gap).Children(func() {
			well := ui.Box(c).Shrink(0).Radius(4).Background(theme.Background).Clip()
			switch {
			case drawer && gallery:
				well.FillWidth().AspectRatio(1)
			case gallery:
				_, _, imageHeight := options.dimensions()
				well.FillWidth().Height(imageHeight)
			case drawer:
				well.Size(36, 36)
			default:
				well.Size(50, 36)
			}
			if observe != nil {
				well.Draw(observe)
			}
			well.Children(func() {
				if !asset.Missing && selected && preview.Status.Kind == previewViewReady && preview.Bitmap != nil {
					fit := ui.Contain
					if gallery && !options.contain {
						fit = ui.Cover
					}
					ui.Image(c, preview.Bitmap).Fill().Fit(fit)
					return
				}
				if poster != nil {
					fit := ui.Cover
					if gallery && options.contain {
						fit = ui.Contain
					}
					ui.Image(c, poster).Fill().Fit(fit)
					return
				}
				ui.Row(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					if !drawer {
						ui.Text(c, kind).FontSize(10).TextColor(theme.TextMuted)
					}
				})
			})
			renderAssetCardCaption(c, asset, dimensions, gallery, options, theme, drawer)
		})
	})
}

func renderAssetCardCaption(c *ui.Context, asset service.LibraryRow, dimensions string, gallery bool, options assetGalleryOptions, theme *ui.Theme, drawer bool) {
	if drawer && !gallery {
		ui.Text(c, asset.FileName).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12).TextColor(theme.Text)
		return
	}
	filename := !gallery || !options.hideFilename
	status := dimensions
	if gallery && options.hideDimensions {
		status = ""
	}
	statusColor := theme.TextMuted
	switch {
	case drawer:
		if status == "Unknown dimensions" {
			status = ""
		}
	case asset.Missing:
		status, statusColor = "Missing source", theme.Danger
	case asset.Placed && status == "":
		status = "On canvas"
	case asset.Placed:
		status += " · on canvas"
	}
	tags := gallery && options.showTags && len(asset.Tags) > 0
	prompt := gallery && options.showPrompt && asset.PromptText != ""
	if !filename && status == "" && !tags && !prompt {
		return
	}
	caption := ui.Column(c).MinWidth(0).Gap(theme.Space(1))
	if gallery {
		caption.FillWidth()
		if drawer {
			caption.Gap(2).Padding(6)
		}
	} else {
		caption.Grow(1)
	}
	caption.Children(func() {
		if filename {
			ui.Text(c, asset.FileName).FillWidth().SingleLine().Ellipsis("…").FontWeight(600).TextColor(theme.Text)
		}
		if status != "" {
			ui.Text(c, status).FillWidth().SingleLine().Ellipsis("…").FontSize(11).TextColor(statusColor)
		}
		if tags {
			ui.Text(c, joinTags(asset.Tags)).FillWidth().SingleLine().Ellipsis("…").FontSize(11).TextColor(theme.TextMuted)
		}
		if prompt {
			ui.Text(c, asset.PromptText).FillWidth().Wrap().MaxLines(2).FontSize(11).TextColor(theme.TextMuted)
		}
	})
}

func assetListItemLabel(id int64, fileName string) string {
	return fmt.Sprintf("Asset list item %d: %s", id, fileName)
}

func joinTags(tags []string) string {
	if len(tags) == 0 {
		return "None"
	}
	result := tags[0]
	for _, tag := range tags[1:] {
		result += ", " + tag
	}
	return result
}

func renderAssetListRows(c *ui.Context, assets []service.LibraryRow, visible iter.Seq[int], selectedID int64, actions workspaceActions, theme *ui.Theme, preview previewPane, paint *assetPosterPaint) *service.LibraryRow {
	var selected *service.LibraryRow
	var extraSelection map[int64]bool
	if len(actions.SelectedAssetIDs) != 0 {
		extraSelection = make(map[int64]bool, len(actions.SelectedAssetIDs))
		for _, id := range actions.SelectedAssetIDs {
			extraSelection[id] = true
		}
	}
	for i := range visible {
		asset := assets[i]
		primary := asset.ID == selectedID
		isSelected := primary || extraSelection[asset.ID] || slices.Contains(actions.SelectedCanvasIDs, asset.ID)
		if primary {
			selected = &assets[i]
		}
		renderAssetCard(c, asset, primary, isSelected, actions, theme, preview, paint, false)
	}
	return selected
}

func renderAssetCard(c *ui.Context, asset service.LibraryRow, primary, selected bool, actions workspaceActions,
	theme *ui.Theme, preview previewPane, paint *assetPosterPaint, gallery bool,
) ui.Element {
	if !primary {
		preview = previewPane{}
	}
	var poster *ui.Bitmap
	var observe func(*ui.Painter, ui.Rect)
	if (paint != nil && (!primary || actions.Drawers.assetsVisible) || paint == nil && preview.Bitmap == nil) && actions.AssetsPoster != nil && asset.ID > 0 && !asset.Missing && !asset.Trashed {
		key := assetPosterKey(asset)
		poster = actions.AssetsPoster(key)
		if paint != nil {
			observe = func(p *ui.Painter, bounds ui.Rect) { paint.add(key, bounds, p.Visible()) }
		}
	}
	row := assetImageCard(c, asset, selected, preview, poster, observe, theme, gallery, actions.GalleryOptions, actions.Drawers.assetsVisible).Checked(selected)
	if actions.AssetRowFocus != nil && row.Focused() {
		row.Bind(actions.AssetRowFocus)
	}
	if actions.AssetRowDrag != nil {
		actions.AssetRowDrag(row, asset)
	}
	if actions.AssetRowMenu != nil {
		actions.AssetRowMenu(row, asset.ID)
	}
	if actions.RevealAssetID > 0 && actions.RevealAssetID == asset.ID {
		row.Focus()
		row.ScrollIntoView()
	}
	if row.DoubleClicked() && actions.OpenLightbox != nil {
		actions.OpenLightbox(asset.ID)
	}
	if row.Clicked() && actions.ClickAssetListRow != nil {
		actions.ClickAssetListRow(asset.ID, row.ClickModifiers())
	}
	return row
}

func observeAssetPosters(surface ui.Element, actions workspaceActions, paint *assetPosterPaint) {
	surface.Draw(func(_ *ui.Painter, _ ui.Rect) { paint.len = 0 }).
		DrawOver(func(_ *ui.Painter, _ ui.Rect) { actions.SetAssetsPosters(paint.keys[:paint.len]) })
}

// Focus the containing surface if the previously focused asset was omitted
// from this build. A bound element from a prior frame does not Resolve.
func restoreMissingAssetFocus(c *ui.Context, asset *ui.Handle, surface ui.Element) {
	if asset != nil && asset.Focused(c) && !c.Resolve(*asset).Valid() {
		surface.Focus()
	}
}
