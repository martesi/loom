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
func assetImageCard(c *ui.Context, asset service.LibraryRow, selected bool, preview previewPane, poster *ui.Bitmap, observe func(*ui.Painter, ui.Rect), theme *ui.Theme, gallery bool, options assetGalleryOptions) ui.Element {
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
	return ui.ButtonBase(c.Key(asset.ID)).FillWidth().MinWidth(0).Padding(theme.Space(2)).Radius(6).Background(theme.Surface).
		Border(1, border).Clip().Label(assetListItemLabel(asset.ID, asset.FileName)).
		Description(description).Children(func() {
		var body ui.Element
		if gallery {
			body = ui.Column(c)
		} else {
			body = ui.Row(c).AlignItems(ui.Center)
		}
		body.FillWidth().MinWidth(0).Gap(theme.Space(2)).Children(func() {
			well := ui.Box(c).Shrink(0).Radius(4).Background(theme.Background).Clip()
			if gallery {
				_, _, imageHeight := options.dimensions()
				well.FillWidth().Height(imageHeight)
			} else {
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
					ui.Text(c, kind).FontSize(10).TextColor(theme.TextMuted)
				})
			})
			caption := ui.Column(c).MinWidth(0).Gap(theme.Space(1))
			if gallery {
				caption.FillWidth()
			} else {
				caption.Grow(1)
			}
			caption.Children(func() {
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
	if paint != nil && !primary && asset.ID > 0 && !asset.Missing && !asset.Trashed {
		key := assetPosterKey(asset)
		poster = actions.AssetsPoster(key)
		observe = func(p *ui.Painter, bounds ui.Rect) { paint.add(key, bounds, p.Visible()) }
	}
	row := assetImageCard(c, asset, selected, preview, poster, observe, theme, gallery, actions.GalleryOptions).Checked(selected)
	if actions.AssetRowFocus != nil && row.Focused() {
		row.Bind(actions.AssetRowFocus)
	}
	if actions.AssetRowDrag != nil {
		actions.AssetRowDrag(row, asset)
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
