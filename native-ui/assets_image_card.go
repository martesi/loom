package nativeui

import (
	"fmt"
	"iter"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

// assetImageCard reuses the inspector's selected bitmap; other rows use cached posters.
func assetImageCard(asset service.LibraryRow, selected func() bool, preview func() previewPane, poster func() *ui.Bitmap, observe func(ui.Element), theme *ui.Theme, gallery bool, options assetGalleryOptions, drawer bool) ui.Element {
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
	c := ui.Current()
	border := func() s.Color {
		if drawer && !extendedWorkspace {
			if selected() {
				return c.Theme().Accent
			}
			return c.Theme().Border
		}
		if selected() {
			return theme.Accent
		}
		return theme.Border
	}
	row := ui.ButtonBase().Key(asset.ID).Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Label(assetListItemLabel(asset.ID, asset.FileName)).
		Description(func() string {
			if selected() {
				return "Selected. " + description
			}
			return description
		}).Checked(selected)
	if drawer && !gallery {
		if extendedWorkspace {
			row.Style(s.Padding(6, theme.Space(2)), s.Checked(s.Background(theme.Selection)))
		} else {
			c := ui.Current()
			row.Style(s.Padding(6), s.Radius(8), s.BorderWidth(1), s.BorderColor(border),
				s.Background(func() s.Color { return c.Theme().Background }),
				s.Dynamic(func() s.Attr { return s.Checked(s.Background(c.Theme().Selection)) }))
		}
		row.Style(s.Hover(s.Background(s.RGBA(0, 0, 0, .03))))
	} else if drawer {
		if !extendedWorkspace {
			row.Style(s.Padding(4), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(border))
		} else {
			row.Style(s.Radius(6)).Style(s.Background(theme.Surface)).Style(s.BorderWidth(1), s.BorderColor(border))
		}
	} else {
		row.Style(s.Padding(theme.Space(2))).Style(s.Radius(6)).Style(s.Background(theme.Surface)).Style(s.BorderWidth(1), s.BorderColor(border))
	}
	return row.Children(func() {
		var body ui.Element
		if gallery {
			body = ui.Column()
		} else {
			body = ui.Row().Style(s.Align(s.Center))
		}
		gap := theme.Space(2)
		if drawer && gallery {
			gap = 0
		}
		body.Style(s.Width(s.Fill)).Style(s.MinWidth(0)).Style(s.Gap(gap)).Children(func() {
			well := ui.Box().Style(s.NoShrink(true), s.Radius(4), s.Background(theme.Background), s.Overflow(s.Clip))
			if drawer && !extendedWorkspace {
				well.Style(s.Background(s.Palette.Background))
			}
			switch {
			case drawer && gallery:
				if !extendedWorkspace {
					well.Style(s.Width(s.Fill), s.Height(80), s.Radius(7))
				} else {
					well.Style(s.Width(s.Fill)).Style(s.AspectRatio(1))
				}
			case gallery:
				_, _, imageHeight := options.dimensions()
				well.Style(s.Width(s.Fill)).Style(s.Height(imageHeight))
			case drawer && !extendedWorkspace:
				well.Style(s.Width(36), s.Height(28), s.Radius(6))
			case drawer:
				well.Style(s.Width(36), s.Height(36))
			default:
				well.Style(s.Width(50), s.Height(36))
			}
			if observe != nil {
				observe(well)
			}
			type assetCardSource struct {
				bitmap *ui.Bitmap
				fit    ui.Fit
			}
			bitmap := func() assetCardSource {
				if selected() && !asset.Missing {
					preview := preview()
					if preview.Status.Kind == previewViewReady && preview.Bitmap != nil {
						fit := ui.Contain
						if gallery && !options.contain {
							fit = ui.Cover
						}
						return assetCardSource{preview.Bitmap, fit}
					}
				}
				fit := ui.Cover
				if gallery && options.contain {
					fit = ui.Contain
				}
				return assetCardSource{poster(), fit}
			}

			well.Children(func() {
				ui.DynamicOn(bitmap, func(src assetCardSource) {
					if src.bitmap != nil {
						ui.Image(src.bitmap).Fit(src.fit).Style(s.Width(s.Fill), s.Height(s.Fill))
					} else if !drawer {
						ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
							ui.Text(kind).Style(s.FontSize(10), s.TextColor(theme.TextMuted))
						})
					}
				})
			})
			renderAssetCardCaption(asset, dimensions, gallery, options, theme, drawer)
		})
	})
}

func renderAssetCardCaption(asset service.LibraryRow, dimensions string, gallery bool, options assetGalleryOptions, theme *ui.Theme, drawer bool) {
	if drawer && gallery && !extendedWorkspace {
		ui.Text(asset.FileName).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.Margin(4, 0, 0), s.TextColor(s.Palette.Text))
		return
	}
	if drawer && !gallery {
		ink := theme.Text
		if !extendedWorkspace {
			ink = s.Palette.Text
		}
		ui.Text(asset.FileName).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(ink))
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
	if !filename && status == "" && !tags {
		return
	}
	caption := ui.Column().Style(s.MinWidth(0), s.Gap(theme.Space(1)))
	if gallery {
		caption.Style(s.Width(s.Fill))
		if drawer {
			caption.Style(s.Gap(2)).Style(s.Padding(6))
		}
	} else {
		caption.Style(s.Grow(1))
	}
	caption.Children(func() {
		if filename {
			ui.Text(asset.FileName).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(600), s.TextColor(theme.Text))
		}
		if status != "" {
			ui.Text(status).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(statusColor))
		}
		if tags {
			ui.Text(joinTags(asset.Tags)).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(theme.TextMuted))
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

func renderAssetListRows(assets []service.LibraryRow, visible iter.Seq[int], selectedID int64, actions workspaceActions, theme *ui.Theme, preview previewPane, paint *assetPosterPaint) *service.LibraryRow {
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
		renderAssetListRow(asset, primary, isSelected, actions, theme, preview, paint)
	}
	return selected
}

func renderAssetListRow(asset service.LibraryRow, primary, isSelected bool, actions workspaceActions,
	theme *ui.Theme, preview previewPane, paint *assetPosterPaint,
) {
	if actions.AssetRowMenuButton == nil {
		renderAssetCard(asset, primary, isSelected, actions, theme, preview, paint, false)
		return
	}
	ui.Box().Key(asset.ID).Style(s.Width(s.Fill)).Children(func() {
		row := renderAssetCard(asset, primary, isSelected, actions, theme, preview, paint, false)
		show := func() bool {
			if actions.AssetSelected != nil {
				return actions.AssetSelected(true, asset.ID)
			}
			return isSelected
		}
		row.Style(s.PaddingRight(func() float32 {
			if show() {
				return 30
			}
			return 6
		}))
		ui.Show(show, func() {
			trigger := ui.ButtonBase().Label("Asset actions").Tooltip("Asset actions").
				Style(s.Position(s.Absolute), s.Right(6), s.Top(10), s.Width(22), s.Height(22), s.Radius(4),
					s.Background(theme.Background), s.BorderWidth(1), s.BorderColor(theme.Accent.Alpha(.25)), s.Hover(s.Background(theme.SurfaceHover))).
				Draw(func(p *ui.Painter, b ui.Rect) {
					ink := theme.TextMuted
					if !extendedWorkspace {
						ink = p.Theme().TextMuted
					}
					drawFloatingAssetIcon(p, b, floatingRowActionsIcon, 12, ink)
				})
			if !extendedWorkspace {
				trigger.Style(s.Background(s.Palette.Background), s.BorderColor(s.Palette.Accent.Alpha(.25)), s.Hover(s.Background(s.Palette.SurfaceHover)))
			}
			actions.AssetRowMenuButton(row, trigger, asset.ID)
		})
	})
}

func renderAssetCard(asset service.LibraryRow, primary, selected bool, actions workspaceActions,
	theme *ui.Theme, preview previewPane, paint *assetPosterPaint, gallery bool,
) ui.Element {
	currentPreview := func() previewPane {
		if actions.ReadAssetDetails != nil && !actions.Drawers.assetsVisible {
			details := actions.ReadAssetDetails()
			if details.primary == asset.ID {
				return details.preview
			}
			return previewPane{}
		}
		if primary {
			return preview
		}
		return previewPane{}
	}
	poster := func() *ui.Bitmap { return nil }
	var observe func(ui.Element)
	if actions.AssetsPoster != nil && asset.ID > 0 && !asset.Missing && !asset.Trashed {
		key := assetPosterKey(asset)
		poster = func() *ui.Bitmap {
			if gallery && paint != nil {
				return actions.AssetsPoster(paint.key(key))
			}
			return actions.AssetsPoster(key)
		}
		if paint != nil {
			observe = func(well ui.Element) { paint.mount(asset, actions.GalleryOptions.contain, well) }
		}
	}
	isSelected := func() bool {
		if actions.AssetSelected != nil {
			return actions.AssetSelected(actions.Drawers.assetsVisible, asset.ID)
		}
		return selected
	}
	row := assetImageCard(asset, isSelected, currentPreview, poster, observe, theme, gallery, actions.GalleryOptions, actions.Drawers.assetsVisible)
	if actions.AssetFocused != nil || actions.AssetRowFocus != nil {
		row.OnFocus(func(focused bool) {
			if !focused {
				return
			}
			if actions.AssetRowFocus != nil {
				*actions.AssetRowFocus = row
			}
			if actions.AssetFocused != nil {
				actions.AssetFocused(asset.ID, row)
			}
		})
	}
	if actions.AssetRowDrag != nil {
		actions.AssetRowDrag(row, asset)
	}
	if actions.AssetRowMenu != nil {
		actions.AssetRowMenu(row, asset.ID)
	}
	if actions.RevealAssetID == 0 && actions.RestoreAssetFocus != nil && actions.RestoreAssetFocus() == asset.ID {
		row.Focus(ui.FocusOptions{PreventScroll: true})
	}
	if actions.LightboxReturnRow != nil {
		ui.Watch(actions.LightboxReturnRow, func(id, _ int64) {
			if id == asset.ID {
				row.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
	}
	if actions.RevealAssetID > 0 && actions.RevealAssetID == asset.ID {
		row.AutoFocus()
	}
	if actions.OpenLightbox != nil {
		row.OnPointer(func(event ui.PointerEvent) {
			if event.Kind == ui.PointerRelease && event.Button == 0 && event.Clicks == 2 {
				bounds := row.Bounds()
				if event.X >= 0 && event.Y >= 0 && event.X < bounds.W && event.Y < bounds.H {
					actions.OpenLightbox(asset.ID)
				}
			}
		})
	}
	if actions.ClickAssetListRow != nil {
		row.OnClick(func() {
			actions.ClickAssetListRow(asset.ID, ui.Current().Modifiers())
		})
	}
	return row
}

func observeAssetPosters(surface ui.Element, actions workspaceActions, paint *assetPosterPaint) {
	observeAssetPostersWithScroll(surface, actions, paint, ui.NewScrollState())
}

func observeAssetPostersWithScroll(surface ui.Element, actions workspaceActions, paint *assetPosterPaint, scroll *ui.ScrollState) {
	surface.TrackScroll(scroll).DrawOver(func(p *ui.Painter, _ ui.Rect) {
		clip, viewport := p.Visible(), surface.Bounds()
		left, top := max(clip.X, viewport.X), max(clip.Y, viewport.Y)
		right, bottom := min(clip.X+clip.W, viewport.X+viewport.W), min(clip.Y+clip.H, viewport.Y+viewport.H)
		paint.collect(ui.Rect{X: left, Y: top, W: max(0, right-left), H: max(0, bottom-top)}, p.Scale())
		actions.SetAssetsPosters(paint.keys[:paint.len])
	})
	ui.Effect(func() {
		scroll.X()
		scroll.Y()
		surface.Repaint()
	})
}

// Focus the containing surface if the previously focused asset was omitted
// from this build. A bound element from a prior frame does not Resolve.
func restoreMissingAssetFocus(asset *ui.Element, surface ui.Element) {
	if asset != nil && asset.Focused() && !asset.Valid() {
		surface.Focus()
	}
}
