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

func (d *Desktop) pruneDrawerSelectionAfterReloadOnUI() {
	if d.assetFolder != nil && d.assetFolder.pending {
		return
	}
	d.pruneDrawerAssetSelectionOnUI()
	if !slices.Contains(d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor) {
		d.canvasDrawers.assetsAnchor = 0
	}
}

func (d *Desktop) setDrawerAssetSelectionOnUI(ids []int64, anchor int64) {
	if d.drawerAssetsVisibleOnUI() {
		d.updateDrawerAssetSelectionOnUI(ids, anchor)
	}
}

func (d *Desktop) updateDrawerAssetSelectionOnUI(ids []int64, anchor int64) {
	posterScope := d.currentAssetPosterScopeOnUI()
	d.canvasDrawers.assetsSelection, d.canvasDrawers.assetsAnchor, d.canvasDrawers.assetsActive = ids, anchor, true
	d.bumpPaletteContextOnUI()
	if d.canvasPosterDemand.drawer == posterScope {
		// Selection changes the palette context, not the visible poster rows.
		d.canvasPosterDemand.drawer = d.currentAssetPosterScopeOnUI()
	}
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

func (d *Desktop) selectAllDrawerAssetsOnUI() bool {
	if (!d.drawerAssetsVisibleOnUI() && !d.canvasSelectionUsesAssetsOnUI()) || !d.canSelectActiveSurfaceOnUI() {
		return false
	}
	ids := d.currentVisibleAssetIDsOnUI()
	if len(ids) == 0 {
		return false
	}
	d.updateDrawerAssetSelectionOnUI(ids, d.canvasDrawers.assetsAnchor)
	return true
}

func (d *Desktop) renderCanvasAssetsNavigator(c *ui.Context, data *WorkspaceData, actions workspaceActions, theme *ui.Theme) {
	drawers := &d.canvasDrawers
	label := "Assets drawer"
	if drawers.assetsPinned {
		label = "Pinned Assets"
	}
	panel := ui.Column(c.Key("pinned-assets")).FillWidth().FillHeight().MinHeight(0).Padding(2, 8, 10).
		Gap(6).Clip().Role(ui.RoleRegion).Label(label).Focusable()
	panel.Bind(&drawers.assetsHandle)

	actions.ClickAssetListRow = d.clickDrawerAssetOnUI
	actions.SelectAllAssets = func() { d.selectAllDrawerAssetsOnUI() }
	actions.SelectedAssetIDs, actions.SelectedCanvasIDs = drawers.assetsSelection, nil
	actions.AssetRowFocus = nil
	if drawers.assetsRevealID > 0 {
		actions.RevealAssetID, drawers.assetsRevealID = drawers.assetsRevealID, 0
	}
	actions.AssetRowDrag = func(row ui.Element, asset service.LibraryRow) {
		d.bindCanvasAssetDragOnUI(drawers.assetsPlacement, row, asset, d.assetFolderDragSourceOnUI(asset, true))
	}
	actions.AssetFolderDrop, actions.NewAssetFolder = d.drawerFolderDropActionOnUI(theme), nil
	actions.RetryTrashCleanup = nil
	actions.AssetRowMenu = func(row ui.Element, id int64) { d.assetRowMenuForSurfaceOnUI(row, id, true) }
	actions.AssetsPoster, actions.SetAssetsPosters = actions.CanvasPoster, d.drawerPosterDemandActionOnUI()
	actions.OpenLightbox = func(id int64) { d.openLightboxFromAssetsOnUI(id, true) }
	assets, visible, actions := assetNavigatorRows(data, actions)
	folder := actions.AssetFolder
	actions.AssetGallery = actions.AssetGallery && folder == nil
	visibleCount := 0
	for range visible {
		visibleCount++
	}
	var primary int64
	if len(drawers.assetsSelection) != 0 {
		primary = drawers.assetsSelection[0]
	}

	panel.Children(func() {
		d.renderCanvasDrawerHeader(c, false)
		workspace, generation := d.workspace, d.generation
		ui.Column(c.Key("assets-library")).FillWidth().Grow(1).MinWidth(0).MinHeight(0).Gap(6).
			ObserveInput(func(event ui.InputEvent) {
				if event.Kind == ui.InputPointerDown && event.Button == 0 {
					d.runOnUI(func() {
						if d.workspace == workspace && d.generation == generation && d.drawerAssetsVisibleOnUI() &&
							d.canSelectActiveSurfaceOnUI() {
							// The body owns selection after a normal click, even on
							// browse controls. Toolkit overlays are outside this node.
							drawers.assetsActive = true
						}
					})
				}
			}).Children(func() {
			ui.Row(c).FillWidth().Role(ui.RoleGroup).Label("Asset browsing mode").Children(func() {
				if renderCanvasAssetTab(c, "All Assets", folder == nil).Clicked() && folder != nil {
					actions.ShowAllAssets()
				}
				if renderCanvasAssetTab(c, "Folders", folder != nil).Clicked() && folder == nil {
					actions.ChangeAssetFolder("")
				}
			})
			if folder == nil {
				d.renderCanvasAssetControls(c, actions, theme)
			} else if move := d.assetFolderMove; move != nil && move.failed && actions.AssetFolderMoveNotice != "" {
				ui.Text(c, actions.AssetFolderMoveNotice).Wrap().TextColor(theme.TextMuted)
			}
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				label := "%d assets"
				if visibleCount == 1 {
					label = "%d asset"
				}
				ui.Textf(c, label, visibleCount).FontSize(11).TextColor(theme.TextMuted)
				ui.Textf(c, "%d selected", len(drawers.assetsSelection)).FontSize(11).TextColor(theme.TextMuted)
				if visibleCount > 0 && (folder == nil || !folder.pending && !folder.failed) {
					label := "Select all results"
					if folder != nil {
						label = "Select all files in folder"
					}
					button := ui.ButtonBase(c).Label(label).Padding(2, 0)
					button.Children(func() { ui.Text(c, label).FontSize(11).FontWeight(600).Underline() })
					if button.Clicked() {
						d.selectAllDrawerAssetsOnUI()
					}
				}
			})
			if actions.AssetGallery && visibleCount > 0 {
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
					rows := ui.Column(c).FillWidth()
					if folder != nil {
						rows.Gap(4)
					}
					rows.Children(func() {
						if folder != nil {
							renderAssetFolderEntries(c, folder, actions, theme)
						}
						renderAssetEmptyStatus(c, actions, theme, len(assets), visibleCount)
						renderAssetListRows(c, assets, visible, primary, actions, theme, previewPane{}, paint)
					})
				})
			}
		})
	})
}

func renderCanvasAssetTab(c *ui.Context, label string, selected bool) ui.Element {
	tab := ui.ButtonBase(c).Label(label).Checked(selected).Grow(1).Height(32).Radius(4).Center()
	theme := c.Theme()
	ink := theme.TextMuted
	if selected {
		tab.Background(canvasPrimarySoft(theme))
		ink = theme.Text
	} else if tab.Hovered() {
		tab.Background(theme.Text.Alpha(.03))
	}
	return tab.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(ink) })
}
