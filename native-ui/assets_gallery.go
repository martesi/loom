package nativeui

import (
	"iter"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func renderAssetLayoutChoice(c *ui.Context, actions workspaceActions) {
	ui.Row(c).Role(ui.RoleGroup).Label("Asset view").Gap(c.Theme().Space(1)).Children(func() {
		if ui.Button(c, "List").Label("Asset list view").Checked(!actions.AssetGallery).Clicked() {
			actions.SetAssetGallery(false)
		}
		if ui.Button(c, "Gallery").Label("Asset gallery view").Checked(actions.AssetGallery).Clicked() {
			actions.SetAssetGallery(true)
		}
	})
}

type assetGalleryState struct {
	grid               ui.GridState
	focus              ui.Handle
	chosen             ui.Selection[int64]
	cursor             int
	cursorID           int64
	primary            int64
	selectAllRequested bool
	horizontal         ui.Key
}

func renderAssetGallery(c *ui.Context, assets []service.LibraryRow, visible iter.Seq[int], selectedID int64,
	actions workspaceActions, theme *ui.Theme, preview previewPane,
) *service.LibraryRow {
	indices := slices.Collect(visible)
	var selected *service.LibraryRow
	var paint *assetPosterPaint
	if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
		paint = &assetPosterPaint{}
	}
	drawer := actions.Drawers.assetsVisible
	surface := ui.Column(c.Key(actions.WorkspaceGeneration)).Grow(1).MinWidth(0).MinHeight(0).FillHeight()
	if !drawer {
		surface.Padding(theme.Space(2))
	}
	state := ui.Local(surface, "gallery", func() assetGalleryState { return assetGalleryState{cursor: -1} })
	surface.Children(func() {
		state.grid.Key = func(i int) any { return assets[indices[i]].ID }
		state.grid.Label = func(i int) string { return assets[indices[i]].FileName }
		state.grid.Selected = &state.cursor
		state.grid.Selection = &state.chosen
		state.chosen.Clear()
		if selectedID > 0 {
			state.chosen.Add(selectedID)
		}
		for _, id := range actions.SelectedAssetIDs {
			state.chosen.Add(id)
		}
		for _, id := range actions.SelectedCanvasIDs {
			state.chosen.Add(id)
		}
		selectedIndex, cursorIndex, revealIndex := -1, -1, -1
		for i, index := range indices {
			id := assets[index].ID
			if id == selectedID {
				selected, selectedIndex = &assets[index], i
			}
			if id == state.cursorID {
				cursorIndex = i
			}
			if id == actions.RevealAssetID {
				revealIndex = i
			}
		}
		switch {
		case revealIndex >= 0:
			state.cursor = revealIndex
		case (state.primary != selectedID || cursorIndex < 0) && selectedIndex >= 0:
			state.cursor = selectedIndex
		case len(indices) != 0 && c.WindowActive() && !state.focus.Focused(c):
			// Re-enter on the selected card, not a card passed over with the arrow keys.
			state.cursor = max(0, selectedIndex)
		case cursorIndex >= 0:
			state.cursor = cursorIndex
		case len(indices) != 0:
			state.cursor = 0
		default:
			state.cursor = -1
		}
		state.primary = selectedID
		options := actions.GalleryOptions
		width, height, _ := options.dimensions()
		if drawer {
			width = [...]float32{112, 168, 240}[options.size+1]
			viewport, _ := c.Size()
			pane := float32(canvasDrawerDefaultWidth)
			if actions.Drawers.assetsWidth != nil && *actions.Drawers.assetsWidth > 0 {
				pane = *actions.Drawers.assetsWidth
			}
			if viewport <= canvasDrawerCompactViewport {
				pane = min(canvasDrawerMaxWidth, max(1, viewport-2*canvasDrawerInset))
			}
			contentWidth, gap := max(1, pane-22), theme.Space(2)
			columns := max(1, int((contentWidth+gap)/(width+gap)))
			height = (contentWidth-gap*float32(columns-1))/float32(columns) + 2
			if !options.hideFilename || !options.hideDimensions || options.showTags || options.showPrompt {
				height += 12
			}
			if !options.hideFilename {
				height += 16
			}
			if !options.hideDimensions {
				height += 16
			}
		}
		// GridView rows are fixed height. Reserve room before building visible captions.
		if options.showTags {
			height += 16 + theme.Space(1)
		}
		if options.showPrompt {
			height += 32 + theme.Space(1)
		}
		previousCursor := state.cursor
		grid := ui.GridView(c, &state.grid, len(indices), width, height, func(i int) {
			asset := assets[indices[i]]
			primary := asset.ID == selectedID
			checked := state.chosen.Has(asset.ID)
			renderAssetCard(c, asset, primary, checked, actions, theme, preview, paint, true).FillHeight()
		}).Label("Asset gallery").Grow(1).MinWidth(0).MinHeight(0)
		grid.Bind(&state.focus)
		grid.ObserveInput(func(event ui.InputEvent) {
			switch event.Kind {
			case ui.InputKeyDown:
				if event.Key == ui.KeyA && event.Mods == ui.Cmd && !event.Repeat {
					state.selectAllRequested = true
				}
				if event.Mods & ^ui.Shift == 0 && (event.Key == ui.KeyLeft || event.Key == ui.KeyRight) {
					state.horizontal = event.Key
				}
			case ui.InputCommand:
				if event.Text == "selectAll" {
					state.selectAllRequested = true
				}
			}
		})
		if paint != nil {
			observeAssetPosters(grid, actions, paint)
		}
		// GridView's own selection is a presentation copy. Arrows move its
		// keyboard cursor without changing the application's selection.
		if state.selectAllRequested {
			state.selectAllRequested = false
			if actions.SelectAllAssets != nil && !c.FocusTakesText() {
				actions.SelectAllAssets()
			}
		}
		submitted := grid.Submitted()
		key := state.horizontal
		state.horizontal = ui.KeyUnknown
		if key != ui.KeyUnknown && previousCursor >= 0 {
			gap := theme.Space(2)
			columns := max(1, int((grid.LayoutBounds().W+gap)/(width+gap)))
			step := -1
			if (key == ui.KeyRight) != (c.Direction() == ui.RightToLeft) {
				step = 1
			}
			if next := galleryHorizontalNeighbor(previousCursor, step, columns, len(indices)); next != state.cursor {
				state.cursor = next
				state.grid.ScrollIntoView(next)
				grid.SetChanged()
			}
		}
		if state.cursor >= 0 && state.cursor < len(indices) {
			state.cursorID = assets[indices[state.cursor]].ID
			if actions.ClickAssetListRow != nil && (submitted || grid.Shortcut(0, ui.KeySpace)) {
				actions.ClickAssetListRow(state.cursorID, 0)
			}
		} else {
			state.cursorID = 0
		}
		if revealIndex >= 0 {
			state.grid.ScrollIntoView(revealIndex)
			grid.Focus()
		} else {
			restoreMissingAssetFocus(c, actions.AssetRowFocus, grid)
		}
	})
	return selected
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
