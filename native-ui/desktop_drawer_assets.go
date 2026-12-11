package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) drawerAssetsVisibleOnUI() bool {
	return d.canvasDrawersAvailableOnUI() && d.canvasDrawers.assetsVisible && !d.focusCanvas
}

func (d *Desktop) drawerOwnsAssetSelectionOnUI() bool {
	return d.drawerAssetsVisibleOnUI() && d.canvasDrawers.assetsActive
}

func (d *Desktop) pruneDrawerAssetSelectionOnUI() {
	drawers := &d.canvasDrawers
	if !d.drawerAssetsVisibleOnUI() || len(drawers.assetsSelection) == 0 {
		return
	}
	visible := d.currentVisibleAssetIDsOnUI()
	drawers.assetsSelection = slices.DeleteFunc(drawers.assetsSelection, func(id int64) bool {
		return !slices.Contains(visible, id)
	})
}

func (d *Desktop) setDrawerAssetSelectionOnUI(ids []int64, anchor int64) {
	if !d.drawerAssetsVisibleOnUI() {
		return
	}
	d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor, d.canvasDrawers.assetsActive = ids, anchor, true
	d.bumpPaletteContextOnUI()
}

func (d *Desktop) clickDrawerAssetOnUI(id int64, mods ui.Modifiers) {
	if !d.drawerAssetsVisibleOnUI() || !d.canSelectActiveSurfaceOnUI() {
		return
	}
	drawers := &d.canvasDrawers
	visible := d.currentVisibleAssetIDsOnUI()
	selected, anchor, ok := assetRowSelection(visible, drawers.assetsSelection, drawers.assetsAnchor, id, mods)
	if ok {
		d.setDrawerAssetSelectionOnUI(selected, anchor)
	}
}

func (d *Desktop) selectAllDrawerAssetsOnUI(c *ui.Context) bool {
	if !d.drawerAssetsVisibleOnUI() || !d.canSelectActiveSurfaceOnUI() || c.FocusTakesText() {
		return false
	}
	ids := d.currentVisibleAssetIDsOnUI()
	if len(ids) == 0 {
		return false
	}
	d.setDrawerAssetSelectionOnUI(ids, d.canvasDrawers.assetsAnchor)
	return true
}

func (d *Desktop) renderCanvasAssetsNavigator(c *ui.Context, data *WorkspaceData, actions workspaceActions, theme *ui.Theme) {
	drawers := &d.canvasDrawers
	label := "Assets drawer"
	if drawers.assetsPinned {
		label = "Pinned Assets"
	}
	panel := ui.Column(c.Key("pinned-assets")).Width(canvasAssetsDrawerWidth).FillHeight().MinHeight(0).Padding(10).
		Background(theme.Surface).Border(1, theme.Border).Gap(6).Clip().Role(ui.RoleRegion).Label(label).Focusable()
	panel.Bind(&drawers.assetsHandle)

	actions.ClickAssetListRow = d.clickDrawerAssetOnUI
	actions.SelectAllAssets = func() { d.selectAllDrawerAssetsOnUI(c) }
	actions.SelectedAssetIDs, actions.SelectedCanvasIDs = drawers.assetsSelection, nil
	actions.AssetRowFocus = nil
	actions.AssetRowDrag = func(row ui.Element, asset service.LibraryRow) {
		d.bindCanvasAssetDragOnUI(drawers.assetsPlacement, row, asset, d.assetFolderDragSourceOnUI(asset, true))
	}
	actions.AssetFolderDrop, actions.NewAssetFolder = d.drawerFolderDropActionOnUI(theme), nil
	actions.RetryTrashCleanup = nil
	actions.AssetRowMenu = func(row ui.Element, id int64) { d.assetRowMenuForSurfaceOnUI(row, id, true) }
	actions.AssetsPoster, actions.SetAssetsPosters = actions.CanvasPoster, d.drawerPosterDemandActionOnUI()
	actions.OpenLightbox = func(id int64) { d.openLightboxFromAssetsOnUI(id, true) }
	assets, visible, actions := assetNavigatorRows(data, actions)
	visibleCount := 0
	for range visible {
		visibleCount++
	}
	var primary int64
	if len(drawers.assetsSelection) != 0 {
		primary = drawers.assetsSelection[0]
	}
	showControls := ui.Local(panel, "assets-browse-controls", func() bool { return false })
	panel.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Assets").Role(ui.RoleHeading).FontWeight(650)
			ui.Spacer(c).Grow(1)
			if ui.Button(c, "Close Assets").Clicked() {
				d.setCanvasDrawerOpenOnUI(c, false, false)
			}
		})
		renderAssetLayoutChoice(c, actions)
		if actions.AssetFolder == nil {
			renderAssetSearch(c, actions)
		}
		renderAssetFolderNavigation(c, actions, theme)
		if views := actions.AssetViews.State; views != nil && views.focusPicker {
			*showControls = true
		}
		if ui.Button(c, "Browse controls").Expanded(*showControls).Clicked() {
			*showControls = !*showControls
		}
		if *showControls {
			ui.Scroll(c.Key("drawer-browse")).FillWidth().MaxHeight(160).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					if actions.AssetGallery {
						renderGalleryOptions(c, actions, theme)
					}
					renderAssetBrowseOptions(c, actions, theme, len(assets), visibleCount, 0)
				})
			})
		}
		if actions.AssetGallery {
			renderAssetGallery(c, assets, visible, primary, actions, theme, previewPane{})
		} else {
			list := ui.Scroll(c.Key("drawer-assets")).FillWidth().Grow(1).MinHeight(0).Focusable().
				Role(ui.RoleRegion).Label("Asset list")
			var paint *assetPosterPaint
			if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
				paint = &assetPosterPaint{}
				observeAssetPosters(list, actions, paint)
			}
			list.Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					renderAssetListRows(c, assets, visible, primary, actions, theme, previewPane{}, paint)
				})
			})
		}
	})
}
