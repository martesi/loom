package nativeui

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// The original asset menu glyphs come from Stitch’s active Assets reference.
var assetMenuIcons = map[string]*ui.SVG{
	"copy-file-path":    lightboxCopyIcon,
	"preview":           ui.MustParseSVG([]byte(`<svg fill="none" stroke="#000" viewBox="0 0 24 24"><path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></path></svg>`)),
	"center-on-canvas":  ui.MustParseSVG([]byte(`<svg fill="none" stroke="#000" viewBox="0 0 24 24"><circle cx="12" cy="12" r="3" stroke-width="1.8"></circle><path d="M12 2v3m0 14v3M2 12h3m14 0h3" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></path></svg>`)),
	"copy-original":     ui.MustParseSVG([]byte(`<svg fill="none" stroke="#000" viewBox="0 0 24 24"><rect height="13" rx="2" stroke-width="1.8" width="13" x="9" y="9"></rect><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></path></svg>`)),
	"show-in-folders":   ui.MustParseSVG([]byte(`<svg fill="none" stroke="#000" viewBox="0 0 24 24"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></path><polyline points="15 3 21 3 21 9" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></polyline><line stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" x1="10" x2="21" y1="14" y2="3"></line></svg>`)),
	"archive-selection": ui.MustParseSVG([]byte(`<svg fill="none" stroke="#000" viewBox="0 0 24 24"><polyline points="21 8 21 21 3 21 3 8" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></polyline><rect height="5" stroke-width="1.8" width="22" x="1" y="3"></rect><line stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" x1="10" x2="14" y1="12" y2="12"></line></svg>`)),
	trashAssetsAction:   ui.MustParseSVG([]byte(`<svg fill="none" stroke="#000" viewBox="0 0 24 24"><polyline points="3 6 5 6 21 6" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></polyline><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8"></path></svg>`)),
}

func (d *Desktop) assetRowMenuOnUI(row ui.Element, id int64) {
	d.assetRowMenuForSurfaceOnUI(row, id, false)
}

func (d *Desktop) assetRowMenuForSurfaceOnUI(row ui.Element, id int64, drawer bool) {
	d.attachAssetRowMenuOnUI(row, row, id, drawer, false)
}

func (d *Desktop) attachAssetRowMenuOnUI(row, trigger ui.Element, id int64, drawer bool, fromButton bool) {
	c := ui.Current()
	open := ui.NewSignal(false)
	if drawer && !extendedWorkspace {
		d.holdFloatingAssetsForMenu(open)
	}
	var popup *ui.MenuParts
	var placement []ui.Placement
	if fromButton {
		popup = trigger.MenuBase(open)
		placement = []ui.Placement{{Side: ui.SideBottom, Align: style.End, Offset: 4}}
	} else {
		popup = ui.ContextMenuBase(row, open)
	}
	popup.Popup(func(panel ui.Element) {
		if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
			open.Set(false)
			return
		}
		rows := d.assetMenuRowsForSurfaceOnUI(id, drawer)
		if len(rows) == 0 {
			open.Set(false)
			return
		}
		workspace, generation, revision := d.workspace, d.generation, d.paletteContextRevision
		var actions []ContextMenuAction
		makeAction := func(action, label, group string, dangerous bool, run func()) ContextMenuAction {
			return ContextMenuAction{
				ID: action, Label: label, Group: group, Enabled: true, Dangerous: dangerous,
				Run: func() {
					d.runOnUI(func() {
						if d.workspace != workspace || d.generation != generation || d.paletteContextRevision != revision ||
							!d.assetsNavigatorSurfaceCurrentOnUI(drawer) {
							return
						}
						row.Focus(ui.FocusOptions{PreventScroll: true})
						run()
					})
				},
			}
		}
		add := func(action, label, group string, dangerous bool, run func()) {
			actions = append(actions, makeAction(action, label, group, dangerous, run))
		}
		if !extendedWorkspace && len(rows) == 1 && !rows[0].Trashed {
			if !rows[0].Missing {
				add("preview", "Preview", "preview", false, func() { d.openLightboxFromAssetsOnUI(id, true) })
			}
			if drawer {
				if _, ok := d.assetMenuCenterViewportOnUI(id); ok {
					add("center-on-canvas", "Center on Canvas", "preview", false, func() {
						if viewport, ok := d.assetMenuCenterViewportOnUI(id); ok {
							d.changeCameraOnUI(viewport)
						}
					})
				}
			}
		}
		if d.assetFolder != nil && len(rows) == 1 && assetFolderRenameAllowed(rows[0]) && d.assetLifecycleReadyOnUI() {
			add("rename-folder-asset", "Rename…", "file", false, func() { d.openAssetFolderRenameOnUI(id, drawer) })
		}
		addCompress := func() {
			if d.assetLifecycleReadyOnUI() {
				if targets := assetMenuCompressionRows(rows); len(targets) > 0 {
					add(compressAssetMenuAction, "Compress…", "file", false, func() { d.openAssetMenuCompressionOnUI(id, targets, drawer) })
				}
			}
		}
		if extendedWorkspace {
			addCompress()
		}
		var copyActions []ContextMenuAction
		if scope := d.assetMenuClipboardForRowsOnUI(id, rows, drawer); scope.path != "" && !d.clipboardCopyPending && d.clipboardStageDir != "" {
			copyActions = append(copyActions, makeAction("copy-original", "Copy", "", false, func() { d.copyFilesForScopeOnUI(scope) }))
		}
		if asset := rows[0]; validNativeAssetFilePath(asset) {
			copyActions = append(copyActions, makeAction("copy-file-path", "Copy as Path", "", false, func() { d.copyAssetFilePathOnUI(c, row, asset, drawer) }))
		}
		if len(copyActions) != 0 {
			actions = append(actions, ContextMenuAction{ID: "copy-original", Label: "Copy", Group: "file", Enabled: true})
		}
		if scope, path := d.assetMenuRevealTargetForRowsOnUI(id, rows, drawer); path != "" && d.assetFolderReveal == nil {
			add("show-in-folders", revealFileLabel(), "file", false, func() {
				if d.assetFolderReveal == nil {
					d.startAssetFolderRevealOnUI(nil, scope, path, id, row)
				}
			})
		}
		if !extendedWorkspace {
			addCompress()
		}
		if d.assetLifecycleReadyOnUI() {
			addLifecycle := func(action, label string, dangerous bool) {
				if request := d.assetMenuLifecycleRequestOnUI(id, action, drawer); request != nil {
					add(action, label, "lifecycle", dangerous, func() {
						switch action {
						case trashAssetsAction, purgeAssetsAction, restoreAssetsAction:
							d.startTrashRequestOnUI(request)
						default:
							d.submitAssetLifecycleOnUI(request)
						}
					})
				}
			}
			addLifecycle(restoreAssetsAction, "Restore from trash", false)
			addLifecycle(purgeAssetsAction, "Permanently purge selected assets", true)
			addLifecycle("archive-selection", "Archive", false)
			addLifecycle(trashAssetsAction, "Trash selected Assets", true)
			addLifecycle("unarchive-selection", "Unarchive", false)
		}
		if len(actions) == 0 {
			open.Set(false)
			return
		}
		stylePanel := func(panel ui.Element, width float32) {
			panel.Style(style.MinWidth(width), style.Padding(6, 0), style.Radius(12), style.Background(style.Palette.Background),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, .16)}))
		}
		stylePanel(panel, 212)
		if drawer && !fromButton {
			panel.ObserveInput(func(event ui.InputEvent) {
				if event.Kind == ui.InputKeyDown && event.Key == ui.KeyEscape && event.Mods == 0 {
					c.Post(func() {
						if d.workspace == workspace && d.generation == generation && !open.Peek() {
							row.Focus(ui.FocusOptions{PreventScroll: true})
						}
					})
				}
			})
		}
		styleItem := func(item ui.Element, action ContextMenuAction, submenu bool) ui.Element {
			item.Label(action.Label).Disabled(!action.Enabled).Style(
				style.MinHeight(26), style.Padding(6, 12), style.Radius(0), style.Focused(style.Background(style.Palette.SurfaceHover)))
			ink := style.Palette.Text
			if action.Dangerous {
				ink = style.Palette.Danger
			}
			item.Children(func() {
				row := ui.Row().Style(style.Align(style.Center), style.Gap(10))
				if submenu {
					row.Style(style.Width(style.Fill))
				}
				row.Children(func() {
					icon := ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true)).AccessHidden(true)
					if glyph := assetMenuIcons[action.ID]; glyph != nil {
						iconInk := style.Palette.TextMuted
						if action.Dangerous {
							iconInk = ink
						}
						icon.Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(glyph, b, iconInk) })
					}
					ui.Text(action.Label).Style(style.FontSize(12), style.TextColor(ink))
					if submenu {
						ui.Spacer().Style(style.Grow(1))
						ui.Icon(lightboxNextIcon).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted)).AccessHidden(true)
					}
				})
			})
			return item
		}
		firstEnabled := true
		for i, action := range actions {
			if i > 0 && actions[i-1].Group != action.Group {
				popup.Separator().Style(style.Width(style.Fill), style.Height(1), style.Margin(4, 0), style.Background(style.Palette.Border))
			}
			var item ui.Element
			if action.ID == "copy-original" {
				sub := popup.Submenu()
				item = styleItem(sub.Trigger, action, true)
				sub.Popup(func(panel ui.Element) {
					stylePanel(panel, 144)
					for _, child := range copyActions {
						styleItem(sub.Item(), child, false).OnClick(child.Run)
					}
				})
			} else {
				item = styleItem(popup.Item(), action, false).OnClick(action.Run)
			}
			if firstEnabled && action.Enabled {
				firstEnabled = false
				// MyGo focuses the panel after building a pointer-opened menu.
				c.Post(func() {
					if open.Peek() && ui.Untrack(panel.Focused) {
						item.Focus(ui.FocusOptions{PreventScroll: true})
					}
				})
			}
		}
	}, placement...)
}

const (
	copyPathErrorTitle   = "Couldn’t copy file path"
	copyPathSourceReason = "Loom couldn’t access the source file. Check its location and try again."
	copyPathWriteReason  = "The clipboard couldn’t accept the path. Try again."
)

func (d *Desktop) copyAssetFilePathOnUI(c *ui.Context, trigger ui.Element, asset service.LibraryRow, drawer bool) {
	if d.workspace == nil || d.dispatcher == nil {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	workspace, generation, revision, dispatcher := d.workspace, d.generation, d.assetFileActionRevision, d.dispatcher
	source := fileActionSource(asset)
	d.clipboardCopySequence++
	sequence := d.clipboardCopySequence
	release := d.holdFloatingAssetsForPathCopy(c, drawer)
	if d.revealNotice != nil && d.revealNotice.Peek().title == copyPathErrorTitle {
		d.revealNotice.Set(revealErrorNotice{})
	}
	report := func(reason string) {
		if d.revealNotice != nil && d.lightbox == nil {
			d.revealNotice.Set(revealErrorNotice{title: copyPathErrorTitle, reason: reason, generation: generation, trigger: trigger})
		}
	}
	current := func() bool {
		if d.workspace != workspace || d.generation != generation || d.assetFileActionRevision != revision ||
			d.clipboardCopySequence != sequence {
			return false
		}
		rows := d.assetMenuRowsForSurfaceOnUI(asset.ID, drawer)
		return len(rows) != 0 && validNativeAssetFilePath(rows[0]) && fileActionSource(rows[0]) == source
	}
	go func() {
		defer done()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		target, err := service.ResolveAssetPathForClipboard(ctx, workspace.Repository.Path, asset.ID, asset.FilePath)
		// Even a stale completion must release its own peek hold. The
		// current check below still fences publication to the original scope.
		d.stateMu.Lock()
		closed := d.closed
		d.stateMu.Unlock()
		if closed {
			return
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				if d.closed {
					return
				}
				if !current() {
					release()
					return
				}
				if err != nil {
					release()
					log.Printf("native clipboard operation=copy-asset-path cause_type=%T", err)
					report(copyPathSourceReason)
					return
				}
				d.deferUIEffect(func() {
					c.WriteClipboardThen(target, func(err error) {
						d.runOnUI(func() {
							release()
							if err != nil && current() {
								log.Printf("native clipboard operation=write-asset-path cause_type=%T", err)
								report(copyPathWriteReason)
							}
						})
					})
				})
			})
		})
	}()
}

func (d *Desktop) assetMenuCenterViewportOnUI(id int64) (service.Viewport, bool) {
	if d.arrangeCommandID != 0 || !d.canNavigateCanvasCameraOnUI() {
		return service.Viewport{}, false
	}
	return d.centeredCanvasAssetViewport(d.canvasWorkspaceScopeOnUI(), id)
}

// Clicking an unselected row targets that row only. Clicking a selected row
// keeps the visible selection and puts the clicked row first for item commands.
// Neither case changes the primary selection or its Shift anchor.
func (d *Desktop) assetsNavigatorSurfaceCurrentOnUI(drawer bool) bool {
	if drawer {
		return d.drawerAssetsVisibleOnUI()
	}
	return d.page == assetsPage
}

func (d *Desktop) assetMenuRowsOnUI(id int64) []service.LibraryRow {
	return d.assetMenuRowsForSurfaceOnUI(id, false)
}

func (d *Desktop) assetMenuRowsForSurfaceOnUI(id int64, drawer bool) []service.LibraryRow {
	if id <= 0 || d.closed || d.loading || d.workspace == nil || !d.assetsNavigatorSurfaceCurrentOnUI(drawer) || d.modeReconciliationRequired ||
		d.assetFolder != nil && (d.assetFolder.pending || d.assetFolder.failed) {
		return nil
	}
	if drawer {
		return d.assetMenuRowsForSelectionOnUI(id, d.canvasDrawers.assetsSelection)
	}
	return d.assetMenuRowsForSelectionOnUI(id, append([]int64{d.selectedID}, d.selectedAssetIDs...))
}

func (d *Desktop) assetMenuRowsForSelectionOnUI(id int64, selection []int64) []service.LibraryRow {
	var others []int64
	if slices.Contains(selection, id) {
		others = selection
	}
	wanted := make(map[int64]service.LibraryRow, len(others)+1)
	wanted[id] = service.LibraryRow{}
	for _, other := range others {
		if other > 0 {
			wanted[other] = service.LibraryRow{}
		}
	}
	rows, indices := d.currentVisibleAssetRowsOnUI()
	for index := range indices {
		row := rows[index]
		if _, ok := wanted[row.ID]; ok {
			wanted[row.ID] = row
			if len(wanted) == 1 {
				break
			}
		}
	}
	clicked := wanted[id]
	if clicked.ID != id {
		return nil
	}
	result := []service.LibraryRow{clicked}
	for _, other := range others {
		if row := wanted[other]; other != id && row.ID > 0 {
			result = append(result, row)
		}
	}
	return result
}

func (d *Desktop) drawerAssetLifecycleRequestOnUI(action string) *assetLifecycleRequest {
	if !d.drawerOwnsAssetSelectionOnUI() && d.inspectorUsesAssetsSelectionOnUI() {
		return d.inspectorAssetLifecycleRequestOnUI(d.inspector, action, nil)
	}
	selection := d.canvasDrawers.assetsSelection
	if !d.drawerOwnsAssetSelectionOnUI() || len(selection) == 0 {
		return nil
	}
	switch action {
	case "archive-selection", "unarchive-selection", trashAssetsAction, restoreAssetsAction, purgeAssetsAction:
	default:
		return nil
	}
	request := d.assetMenuLifecycleRequestOnUI(selection[0], action, true)
	if request != nil && (action == trashAssetsAction || action == restoreAssetsAction || action == purgeAssetsAction) && !slices.Equal(request.ids, selection) {
		return nil
	}
	return request
}

func (d *Desktop) assetMenuLifecycleRequestOnUI(id int64, action string, drawer bool) *assetLifecycleRequest {
	if !d.assetLifecycleReadyOnUI() || drawer && action == purgeAssetsAction && !d.trashViewOnUI() {
		return nil
	}
	request := &assetLifecycleRequest{
		source: d.workspace, action: action, batchRevision: d.paletteContextRevision, assetMenuID: id, menuDrawer: drawer,
	}
	return lifecycleRequestForRows(request, d.assetMenuRowsForSurfaceOnUI(id, drawer), drawer)
}

func lifecycleRequestForRows(request *assetLifecycleRequest, rows []service.LibraryRow, strict bool) *assetLifecycleRequest {
	for _, row := range rows {
		switch request.action {
		case trashAssetsAction, restoreAssetsAction:
			// The drawer can list Missing across every status. Do not pass an
			// unavailable file (or a partial drawer selection) to a file action.
			if strict && row.Missing {
				return nil
			}
			if row.Trashed != (request.action == restoreAssetsAction) || row.FilePath == "" {
				continue
			}
			request.batchTargets = append(request.batchTargets, service.TrashBatchTarget{
				ID: row.ID, Path: row.FilePath, TrashedAt: row.TrashedAt,
				Archived: row.Archived, SourceRevision: row.SourceRevision,
			})
		case purgeAssetsAction:
			// Native purge accepts only confirmed, already-trashed rows
			// with a verified file identity, never a live source.
			if !row.Trashed || row.PurgeTarget == nil {
				return nil
			}
			request.purgeTargets = append(request.purgeTargets, *row.PurgeTarget)
		case "archive-selection", "unarchive-selection":
			if row.Trashed || row.Archived == (request.action == "archive-selection") {
				continue
			}
		default:
			return nil
		}
		request.ids = append(request.ids, row.ID)
	}
	if len(request.ids) == 0 {
		return nil
	}
	return request
}

func (d *Desktop) assetMenuClipboardScopeOnUI(id int64) clipboardScope {
	return d.assetMenuClipboardForRowsOnUI(id, d.assetMenuRowsOnUI(id), false)
}

func (d *Desktop) assetMenuClipboardForRowsOnUI(id int64, rows []service.LibraryRow, drawer bool) clipboardScope {
	scope := d.clipboardBaseScopeOnUI()
	if scope.path == "" {
		return clipboardScope{}
	}
	scope.assetMenuID, scope.drawer = id, drawer
	if drawer {
		scope.folder, scope.drawerVisible = d.assetFolder, d.drawerClipboardVisibleOnUI()
	}
	for _, row := range rows {
		if !row.Missing && !row.Trashed && row.FilePath != "" {
			scope.ids = append(scope.ids, row.ID)
		}
	}
	if len(scope.ids) == 0 {
		return clipboardScope{}
	}
	return scope
}

func (d *Desktop) assetMenuRevealTargetOnUI(id int64) (inspectorScope, string) {
	return d.assetMenuRevealTargetForRowsOnUI(id, d.assetMenuRowsOnUI(id), false)
}

func (d *Desktop) assetMenuRevealTargetForRowsOnUI(id int64, rows []service.LibraryRow, drawer bool) (inspectorScope, string) {
	if len(rows) != 1 || rows[0].Missing || rows[0].Trashed || rows[0].FilePath == "" ||
		!d.assetFileActionReadyOnUI() || d.mediaPickerPending {
		return inspectorScope{}, ""
	}
	return inspectorScope{
		path: d.workspace.Repository.Path, generation: d.generation, page: d.page,
		drawer: drawer, folder: d.assetFolder, ids: []int64{id},
	}, rows[0].FilePath
}

func (d *Desktop) showAssetMenuItemInFoldersOnUI(id int64) {
	scope, path := d.assetMenuRevealTargetOnUI(id)
	if path == "" || d.assetFolderReveal != nil || d.competingTrashModalOnUI() {
		return
	}
	d.startAssetFolderRevealOnUI(nil, scope, path, id)
}
