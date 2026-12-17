package nativeui

import (
	"iter"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func renderAssetLayoutChoice(actions workspaceActions) {
	c := ui.Current()
	ui.Row().Role(ui.RoleGroup).Label("Asset view").Style(s.Gap(c.Theme().Space(1))).Children(func() {
		gallery := func() bool {
			if actions.ReadAssetBrowse != nil {
				return actions.ReadAssetBrowse().gallery
			}
			return actions.AssetGallery
		}
		ui.Button("List").Label("Asset list view").Checked(func() bool { return !gallery() }).OnClick(func() {
			actions.SetAssetGallery(false)
		})
		ui.Button("Gallery").Label("Asset gallery view").Checked(gallery).OnClick(func() {
			actions.SetAssetGallery(true)
		})
	})
}

func renderAssetGallery(assets []service.LibraryRow, visible iter.Seq[int], selectedID int64,
	actions workspaceActions, theme *ui.Theme, preview previewPane,
) *service.LibraryRow {
	items := make([]service.LibraryRow, 0)
	var selected *service.LibraryRow
	for i := range visible {
		asset := assets[i]
		items = append(items, asset)
		if asset.ID == selectedID {
			selected = &assets[i]
		}
	}

	renderAssetGalleryItems(func() []service.LibraryRow { return items }, selectedID, actions, theme, preview, ui.NewScrollState())
	return selected
}

func renderAssetGalleryItems(readItems func() []service.LibraryRow, selectedID int64, actions workspaceActions,
	theme *ui.Theme, preview previewPane, scroll *ui.ScrollState,
) {
	c := ui.Current()
	items := ui.Untrack(readItems)
	index := func(items []service.LibraryRow, id int64) int {
		return slices.IndexFunc(items, func(item service.LibraryRow) bool { return item.ID == id })
	}

	var cursorID int64
	if len(items) != 0 {
		cursorID = items[0].ID
	}
	if index(items, selectedID) >= 0 {
		cursorID = selectedID
	}
	reveal := index(items, actions.RevealAssetID)
	if reveal >= 0 {
		cursorID = actions.RevealAssetID
	}
	cursor := ui.NewSignal(cursorID)
	var paint *assetPosterPaint
	if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
		paint = &assetPosterPaint{grid: true}
	}
	drawer := actions.Drawers.assetsVisible
	surface := ui.Column().Key(actions.WorkspaceGeneration).
		Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill))
	if !drawer {
		surface.Style(s.Padding(theme.Space(2)))
	}
	surface.Children(func() {
		options := actions.GalleryOptions
		width, height, _ := options.dimensions()
		if drawer {
			width = [...]float32{112, 168, 240}[options.size+1]
			pane := float32(canvasDrawerDefaultWidth)
			if actions.Drawers.assetsWidth != nil && *actions.Drawers.assetsWidth > 0 {
				pane = *actions.Drawers.assetsWidth
			}
			if !extendedWorkspace {
				width, pane = 110, floatingAssetsWidth
			} else if viewport := c.Size().Peek().Width; viewport <= canvasDrawerCompactViewport {
				// The extended drawer uses this width to seed the fixed cell height.
				pane = min(canvasDrawerMaxWidth, max(1, viewport-2*canvasDrawerInset))
			}
			contentWidth, gap := max(1, pane-22), theme.Space(2)
			columns := max(1, int((contentWidth+gap)/(width+gap)))
			height = (contentWidth-gap*float32(columns-1))/float32(columns) + 2
			if !options.hideFilename || !options.hideDimensions || options.showTags {
				height += 12
			}
			if !options.hideFilename {
				height += 16
			}
			if !options.hideDimensions {
				height += 16
			}
		}
		if options.showTags {
			height += 16 + theme.Space(1)
		}
		if drawer && !extendedWorkspace {
			height = 110
		}
		grid := ui.GridView(readItems, func(asset service.LibraryRow) int64 { return asset.ID },
			func(asset service.LibraryRow, cell ui.ListRow) {
				if drawer && !extendedWorkspace {
					cell.Element().Style(s.Padding(0))
				}
				primary := asset.ID == selectedID
				checked := primary || slices.Contains(actions.SelectedAssetIDs, asset.ID) ||
					slices.Contains(actions.SelectedCanvasIDs, asset.ID)
				renderAssetCard(asset, primary, checked, actions, theme, preview, paint, true).
					Style(s.Height(s.Fill))
			}).
			CellSize(width, height).Select(cursor).
			ItemLabel(func(asset service.LibraryRow) string { return asset.FileName }).
			Label("Asset gallery").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
		if drawer && !extendedWorkspace {
			grid.Style(s.Padding(10), s.Gap(8))
		}
		ui.Watch(func() int64 {
			if !grid.Focused() || !c.WindowActive().Peek() {
				return 0
			}
			primary := selectedID
			if drawer && actions.ReadDrawerSelection != nil {
				primary = 0
				if ids := actions.ReadDrawerSelection(); len(ids) != 0 {
					primary = ids[0]
				}
			} else if !drawer && actions.ReadAssetDetails != nil {
				primary = actions.ReadAssetDetails().primary
			}
			items := readItems()
			if index(items, primary) >= 0 {
				return primary
			}
			if len(items) > 0 {
				return items[0].ID
			}
			return 0
		}, func(id, _ int64) {
			if id > 0 {
				cursor.Set(id)
			}
		})
		grid.OnKey(func(event ui.KeyEvent) bool {
			id := cursor.Peek()
			items := ui.Untrack(readItems)
			switch {
			case event.Key == ui.KeyA && event.Mods == ui.Cmd && !event.Repeat:
				if actions.SelectAllAssets != nil && !c.FocusTakesText() {
					actions.SelectAllAssets()
					return true
				}
			case event.Mods & ^ui.Shift == 0 && (event.Key == ui.KeyLeft || event.Key == ui.KeyRight):
				if current := index(items, id); current >= 0 {
					gap := theme.Space(2)
					columns := max(1, int((grid.LayoutBounds().W+gap)/(width+gap)))
					step := -1
					if (event.Key == ui.KeyRight) != (c.Direction() == ui.RightToLeft) {
						step = 1
					}
					if next := galleryHorizontalNeighbor(current, step, columns, len(items)); next != current {
						cursor.Set(items[next].ID)
						grid.ScrollTo(next, s.Start)
					}
					return true
				}
			case event.Mods == 0 && (event.Key == ui.KeyEnter || event.Key == ui.KeySpace):
				if index(items, id) >= 0 && actions.ClickAssetListRow != nil {
					actions.ClickAssetListRow(id, 0)
					return true
				}
			}
			return false
		})
		if paint != nil {
			observeAssetPostersWithScroll(grid.Element, actions, paint, scroll)
		}
		if reveal >= 0 {
			// GridView maps items to rows using its laid-out column count.
			pending := true
			ui.Watch(func() bool { return grid.Size().Get().Width > 0 }, func(laidOut, _ bool) {
				if !pending || !laidOut {
					return
				}
				pending = false
				if i := index(readItems(), actions.RevealAssetID); i >= 0 {
					grid.ScrollTo(i, s.Start)
				}
			})
			grid.AutoFocus()
		} else {
			restoreMissingAssetFocus(actions.AssetRowFocus, grid.Element)
		}
	})
}

// Choose a visual neighbor instead of wrapping across rows. When the
// last row is short, its nearest neighbor can be in the row above it.
func galleryHorizontalNeighbor(cursor, step, columns, count int) int {
	if col := cursor%columns + step; col < 0 || col >= columns {
		return cursor
	}
	next := cursor + step
	if next >= count {
		next -= columns
	}
	if next < 0 {
		return cursor
	}
	return next
}
