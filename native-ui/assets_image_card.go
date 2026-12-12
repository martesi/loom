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
	border := func() s.Color {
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
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		row.Style(s.Padding(6, 0))
		row.Style(s.Checked(s.Background(theme.Selection)), s.Hover(s.Background(theme.Selection)))
	} else if drawer {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		row.Style(s.Radius(6)).Style(s.Background(theme.Surface)).Style(s.BorderWidth(1), s.BorderColor(border))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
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
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		body.Style(s.Width(s.Fill)).Style(s.MinWidth(0)).Style(s.Gap(gap)).Children(func() {
			// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			well := ui.Box().Style(s.NoShrink(true), s.Radius(4), s.Background(theme.Background), s.Overflow(s.Clip))
			switch {
			case drawer && gallery:
				// TODO(mygo 1.0): .AspectRatio is an attribute now: put s.AspectRatio(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				well.Style(s.Width(s.Fill)).Style(s.AspectRatio(1))
			case gallery:
				_, _, imageHeight := options.dimensions()
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				well.Style(s.Width(s.Fill)).Style(s.Height(imageHeight))
			case drawer:
				// TODO(mygo 1.0): .Size is an attribute now: put s.Width(…), s.Height(…) in the element's Style, given a signal or a function of the state
				well.Style(s.Width(36), s.Height(36))
			default:
				// TODO(mygo 1.0): .Size is an attribute now: put s.Width(…), s.Height(…) in the element's Style, given a signal or a function of the state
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
	if drawer && !gallery {
		// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(asset.FileName).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(theme.Text))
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
	// TODO(mygo 1.0): .Gap(theme.Space(1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	caption := ui.Column().Style(s.MinWidth(0), s.Gap(theme.Space(1)))
	if gallery {
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		caption.Style(s.Width(s.Fill))
		if drawer {
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			caption.Style(s.Gap(2)).Style(s.Padding(6))
		}
	} else {
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		caption.Style(s.Grow(1))
	}
	caption.Children(func() {
		if filename {
			// TODO(mygo 1.0): .TextColor(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(asset.FileName).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(600), s.TextColor(theme.Text))
		}
		if status != "" {
			// TODO(mygo 1.0): .TextColor(statusColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(status).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(statusColor))
		}
		if tags {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(joinTags(asset.Tags)).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(theme.TextMuted))
		}
		if prompt {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(asset.PromptText).Style(s.Width(s.Fill), s.MaxLines(2), s.FontSize(11), s.TextColor(theme.TextMuted))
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
		renderAssetCard(asset, primary, isSelected, actions, theme, preview, paint, false)
	}
	return selected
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
		poster = func() *ui.Bitmap { return actions.AssetsPoster(key) }
		if paint != nil {
			observe = func(well ui.Element) { paint.mount(key, well) }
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
	if actions.RevealAssetID > 0 && actions.RevealAssetID == asset.ID {
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		row.Focus()
		// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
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
	scroll := ui.NewScrollState()
	surface.TrackScroll(scroll).DrawOver(func(p *ui.Painter, _ ui.Rect) {
		clip, viewport := p.Visible(), surface.Bounds()
		left, top := max(clip.X, viewport.X), max(clip.Y, viewport.Y)
		right, bottom := min(clip.X+clip.W, viewport.X+viewport.W), min(clip.Y+clip.H, viewport.Y+viewport.H)
		paint.collect(ui.Rect{X: left, Y: top, W: max(0, right-left), H: max(0, bottom-top)})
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
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		surface.Focus()
	}
}
