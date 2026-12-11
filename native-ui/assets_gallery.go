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
	grid   ui.GridState
	cursor int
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
	surface := ui.Column(c.Key(actions.WorkspaceGeneration)).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Padding(theme.Space(2))
	state := ui.Local(surface, "gallery", func() assetGalleryState { return assetGalleryState{cursor: -1} })
	surface.Children(func() {
		state.grid.Key = func(i int) any { return assets[indices[i]].ID }
		state.grid.Label = func(i int) string { return assets[indices[i]].FileName }
		state.grid.Selected = &state.cursor
		selectedIndex, revealIndex := -1, -1
		for i, index := range indices {
			if assets[index].ID == selectedID {
				selected, selectedIndex = &assets[index], i
			}
			if assets[index].ID == actions.RevealAssetID {
				revealIndex = i
			}
		}
		width, height, _ := actions.GalleryOptions.dimensions()
		grid := ui.GridView(c, &state.grid, len(indices), width, height, func(i int) {
			asset := assets[indices[i]]
			primary := asset.ID == selectedID
			checked := primary || slices.Contains(actions.SelectedAssetIDs, asset.ID) || slices.Contains(actions.SelectedCanvasIDs, asset.ID)
			renderAssetCard(c, asset, primary, checked, actions, theme, preview, paint, true).FillHeight()
		}).Label("Asset gallery").Grow(1).MinWidth(0).MinHeight(0)
		if paint != nil {
			observeAssetPosters(grid, actions, paint)
		}
		// The grid uses the shared selection as its cursor. Its keyboard
		// changes go through the same selection path as a list row.
		switch {
		case grid.Changed() && state.cursor >= 0 && state.cursor < len(indices):
			if actions.ClickAssetListRow != nil {
				actions.ClickAssetListRow(assets[indices[state.cursor]].ID, 0)
			}
		case grid.Submitted() && state.cursor >= 0 && state.cursor < len(indices):
			if actions.OpenLightbox != nil {
				actions.OpenLightbox(assets[indices[state.cursor]].ID)
			}
		default:
			state.cursor = selectedIndex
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
