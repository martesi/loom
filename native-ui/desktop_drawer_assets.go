package nativeui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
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

func (d *Desktop) renderCanvasAssetsNavigator(data *WorkspaceData, actions workspaceActions, theme *ui.Theme) {
	drawers := &d.canvasDrawers
	label := "Assets drawer"
	if drawers.assetsPinned {
		label = "Pinned Assets"
	}
	panel := ui.Column().Key("pinned-assets").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Gap(6), s.Overflow(s.Clip)).Style(s.Padding(2, 8, 10)).
		Role(ui.RoleRegion).Label(label).Focusable()
	if !extendedWorkspace {
		panel.Style(s.Padding(0), s.Gap(0))
	}
	panel.Ref(&drawers.assetsHandle)
	if drawers.focus == assetsDrawerFocus {
		drawers.focus = noCanvasDrawerFocus
		panel.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}

	current := func() workspaceActions {
		if actions.ReadAssetBrowse == nil {
			return actions
		}
		current := actions.RefreshAssetActions()
		current.Drawers = actions.Drawers
		current.ReadAssetBrowse, current.ReadDrawerSelection = actions.ReadAssetBrowse, actions.ReadDrawerSelection
		return current
	}
	folder := d.assetFolder

	panel.Children(func() {
		if extendedWorkspace {
			d.renderCanvasDrawerHeader(false)
		}
		workspace, generation := d.workspace, d.generation
		body := ui.Column().Key("assets-library").Style(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
		if extendedWorkspace {
			body.Style(s.Gap(6))
		}
		body.ObserveInput(func(event ui.InputEvent) {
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
			if extendedWorkspace {
				ui.Row().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label("Asset browsing mode").Children(func() {
					renderCanvasAssetTab("All Assets", folder == nil).OnClick(func() {
						if folder != nil {
							d.runOnUI(d.showAllAssetsOnUI)
						}
					})
					renderCanvasAssetTab("Folders", folder != nil).OnClick(func() {
						if folder == nil {
							d.runOnUI(func() { d.changeAssetFolderOnUI("") })
						}
					})
				})
			}
			if folder == nil {
				if extendedWorkspace {
					d.renderCanvasAssetControls(actions, current, theme)
				} else {
					d.renderFloatingAssetControls(actions, current, theme)
				}
			} else if actions.ReadAssetBrowse != nil {
				ui.DynamicOn(func() string { return actions.ReadAssetBrowse().folderNotice }, func(notice string) {
					if notice != "" {
						ui.Text(notice).Role(ui.RoleStatus).Style(s.TextColor(s.Palette.TextMuted))
					}
				})
			} else if move := d.assetFolderMove; move != nil && move.failed && actions.AssetFolderMoveNotice != "" {
				ui.Text(actions.AssetFolderMoveNotice).Role(ui.RoleStatus).Style(s.TextColor(s.Palette.TextMuted))
			}
			if actions.ReadAssetBrowse == nil {
				d.renderCanvasAssetBrowseRows(data, actions, theme)
			} else {
				ui.Dynamic(func() {
					actions.ReadAssetBrowse()
					d.renderCanvasAssetBrowseRows(data, current(), theme)
				})
			}
		})
	})
}

func (d *Desktop) renderCanvasAssetBrowseRows(data *WorkspaceData, actions workspaceActions, theme *ui.Theme) {
	drawers := &d.canvasDrawers

	actions.ClickAssetListRow = func(id int64, mods ui.Modifiers) {
		d.runOnUI(func() { d.clickDrawerAssetOnUI(id, mods) })
	}
	actions.AssetFolder = d.assetFolder
	actions.ChangeAssetFolder = desktopOnUI(d, d.changeAssetFolderOnUI)
	actions.ShowAllAssets = func() { d.runOnUI(d.showAllAssetsOnUI) }
	actions.SelectAllAssets = func() { d.runOnUI(func() { d.selectAllDrawerAssetsOnUI() }) }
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
	if !extendedWorkspace {
		actions.AssetRowMenuButton = func(row, trigger ui.Element, id int64) {
			d.attachAssetRowMenuOnUI(row, trigger, id, true, true)
		}
	}
	actions.AssetsPoster, actions.SetAssetsPosters = actions.CanvasPoster, d.drawerPosterDemandActionOnUI()
	actions.OpenLightbox = func(id int64) { d.runOnUI(func() { d.openLightboxFromAssetsOnUI(id, true) }) }
	assets, visible, actions := assetNavigatorRows(data, actions)
	folder := actions.AssetFolder
	visibleCount := 0
	for range visible {
		visibleCount++
	}
	var primary int64
	if len(drawers.assetsSelection) != 0 {
		primary = drawers.assetsSelection[0]
	}

	footer := func() {
		bar := ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5), s.Align(s.Center))
		if !extendedWorkspace {
			// Match the 16 DIP shell's inside corners without clipping its popovers.
			bar.Style(s.Padding(7, 12), s.MinHeight(33), s.NoShrink(true), s.Radius(0, 0, 15, 15),
				s.Background(theme.Surface.Alpha(.9)), s.BorderWidth(1, 0, 0), s.BorderColor(theme.Border))
		}
		bar.Children(func() {
			summary := func() {
				label := "%d assets"
				if visibleCount == 1 {
					label = "%d asset"
				}
				ui.Textf(label, visibleCount).Style(s.FontSize(11), s.TextColor(theme.TextMuted))
				if !extendedWorkspace {
					ui.Text("·").Style(s.FontSize(11), s.TextColor(theme.TextMuted)).AccessHidden(true)
				}
				ui.Text(func() string {
					if actions.ReadDrawerSelection != nil {
						return fmt.Sprintf("%d selected", len(actions.ReadDrawerSelection()))
					}
					return fmt.Sprintf("%d selected", len(drawers.assetsSelection))
				}).Style(s.FontSize(11), s.TextColor(theme.TextMuted))
			}
			if extendedWorkspace {
				summary()
			} else {
				ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(summary)
			}
			if visibleCount > 0 && (folder == nil || !folder.pending && !folder.failed) {
				if !extendedWorkspace {
					ui.Box().Style(s.Grow(1))
				}
				label := "Select all results"
				if folder != nil {
					label = "Select all files in folder"
				}
				button := ui.ButtonBase().Label(label).Style(s.Padding(2, 0))
				weight := 600
				if !extendedWorkspace {
					weight = 500
					button.Style(s.Hover(s.TextColor(theme.Accent)))
				}
				button.Children(func() { ui.Text(label).Style(s.FontSize(11), s.FontWeight(weight), s.Underline(true)) })
				button.OnClick(actions.SelectAllAssets)
			}
		})
	}
	if extendedWorkspace {
		footer()
	} else {
		defer footer()
	}
	if actions.AssetGallery && visibleCount > 0 {
		renderAssetGallery(assets, visible, primary, actions, theme, previewPane{})
	} else {
		list := ui.ScrollView().Key("drawer-assets").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Focusable().
			Role(ui.RoleRegion).Label("Asset list")
		var paint *assetPosterPaint
		if actions.SetAssetsPosters != nil && actions.AssetsPoster != nil {
			paint = &assetPosterPaint{}
			observeAssetPosters(list, actions, paint)
		}
		list.Children(func() {
			rows := ui.Column().Style(s.Width(s.Fill))
			if !extendedWorkspace {
				rows.Style(s.Padding(10), s.Gap(6))
			} else if folder != nil {
				rows.Style(s.Gap(4))
			}
			rows.Children(func() {
				if folder != nil {
					renderAssetFolderEntries(folder, actions, theme)
				}
				renderAssetEmptyStatus(actions, theme, len(assets), visibleCount)
				renderAssetListRows(assets, visible, primary, actions, theme, previewPane{}, paint)
			})
		})
	}
}

func renderCanvasAssetTab(label string, selected bool) ui.Element {
	c := ui.Current()
	tab := ui.ButtonBase().Label(label).Checked(selected).Style(s.Grow(1), s.Height(32), s.Radius(4), s.Align(s.Center), s.Justify(s.Center))
	theme := c.Theme()
	ink := s.Palette.TextMuted
	if selected {
		tab.Style(s.Background(canvasPrimarySoft(theme)))
		ink = s.Palette.Text
	} else {
		tab.Style(s.Hover(s.Background(s.Palette.Text.Alpha(.03))))
	}
	return tab.Children(func() { ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(ink)) })
}
