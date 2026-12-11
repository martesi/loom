package nativeui

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const (
	canvasAssetsDrawerWidth    = 240
	canvasInspectorDrawerWidth = 300
	canvasDrawerMinWidth       = canvasAssetsDrawerWidth + canvasInspectorDrawerWidth + 260
)

type canvasDrawerFocus uint8

const (
	noCanvasDrawerFocus canvasDrawerFocus = iota
	canvasViewportFocus
	assetsDrawerFocus
	inspectorDrawerFocus
)

type canvasDrawerState struct {
	assetsPinned, inspectorPinned   bool
	assetsVisible, inspectorVisible bool
	assetsHandle, inspectorHandle   ui.Handle
	focus                           canvasDrawerFocus
}

type pinnedAssetsState struct {
	query  string
	list   ui.ListState
	cursor int
}

type canvasDrawerActions struct {
	assetsPinned, inspectorPinned bool
	assetsVisible, narrow         bool
	assetsHandle                  *ui.Handle
	toggleAssets, toggleInspector func()
	selectAsset                   func(int64)
	renderInspector               func(*ui.Context)
}

func (d *Desktop) inspectorModalOnUI() bool {
	return d.inspector != nil && !d.inspector.docked
}

func (d *Desktop) canvasDrawersAvailableOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.page == canvasPage
}

func (d *Desktop) syncCanvasDrawersOnUI(c *ui.Context) {
	drawers := &d.canvasDrawers
	// Focus hides the drawers without closing the Inspector or changing pins.
	if d.focusCanvas {
		return
	}
	width, _ := c.Size()
	wide := d.canvasDrawersAvailableOnUI() && width >= canvasDrawerMinWidth
	assetsVisible, inspectorVisible := wide && drawers.assetsPinned, wide && drawers.inspectorPinned
	if drawers.assetsVisible && !assetsVisible || drawers.inspectorVisible && !inspectorVisible {
		if d.canvasDrawersAvailableOnUI() && d.lightbox == nil && !d.settingsOpen && !d.promptLibrary.open && !d.palette.Open {
			drawers.focus = canvasViewportFocus
		}
	}
	drawers.assetsVisible, drawers.inspectorVisible = assetsVisible, inspectorVisible

	if !inspectorVisible {
		if d.inspector != nil && d.inspector.docked {
			d.closeInspectorOnUI()
		}
		return
	}
	if d.lightbox != nil || d.trashConfirmation != nil {
		return
	}
	scope := d.inspectorScopeOnUI()
	if scope.path == "" {
		d.closeInspectorOnUI()
		return
	}
	if d.inspector != nil && d.inspector.scope.matches(scope) {
		d.inspector.docked = true
		return
	}
	d.openInspectorOnUI(scope, "")
}

func (d *Desktop) setCanvasDrawerPinnedOnUI(inspector, pinned bool) {
	if !d.canvasDrawersAvailableOnUI() {
		return
	}
	drawers := &d.canvasDrawers
	if inspector {
		drawers.inspectorPinned = pinned
		drawers.focus = inspectorDrawerFocus
	} else {
		drawers.assetsPinned = pinned
		drawers.focus = assetsDrawerFocus
	}
	if !pinned {
		drawers.focus = canvasViewportFocus
	}
	d.bumpPaletteContextOnUI()
}

func (d *Desktop) focusCanvasDrawerOnUI(c *ui.Context) {
	drawers := &d.canvasDrawers
	switch drawers.focus {
	case assetsDrawerFocus:
		if !drawers.assetsVisible {
			if !drawers.assetsPinned {
				drawers.focus = noCanvasDrawerFocus
			}
			return
		}
		if !c.Resolve(drawers.assetsHandle).Valid() {
			return
		}
		drawers.assetsHandle.Focus(c)
	case inspectorDrawerFocus:
		if !drawers.inspectorVisible {
			if !drawers.inspectorPinned {
				drawers.focus = noCanvasDrawerFocus
			}
			return
		}
		if !c.Resolve(drawers.inspectorHandle).Valid() {
			return
		}
		drawers.inspectorHandle.Focus(c)
	case canvasViewportFocus:
		if d.page == canvasPage {
			d.canvasHost.Focus(c)
		}
	}
	drawers.focus = noCanvasDrawerFocus
}

func (d *Desktop) pinnedCanvasAssetOnUI(id int64) bool {
	return id > 0 && d.canvasDrawers.assetsVisible && d.workspace != nil &&
		slices.ContainsFunc(d.workspace.Assets, func(row service.LibraryRow) bool { return row.ID == id && !row.Trashed })
}

func (d *Desktop) canvasDrawerActionsOnUI() canvasDrawerActions {
	if !d.canvasDrawersAvailableOnUI() {
		return canvasDrawerActions{}
	}
	drawers := &d.canvasDrawers
	workspace, generation := d.workspace, d.generation
	valid := func() bool {
		return d.canvasDrawersAvailableOnUI() && d.workspace == workspace && d.generation == generation
	}
	actions := canvasDrawerActions{
		assetsPinned: drawers.assetsPinned, inspectorPinned: drawers.inspectorPinned,
		assetsVisible: drawers.assetsVisible, assetsHandle: &drawers.assetsHandle,
		narrow: drawers.assetsPinned && !drawers.assetsVisible || drawers.inspectorPinned && !drawers.inspectorVisible,
		toggleAssets: func() {
			if valid() {
				d.setCanvasDrawerPinnedOnUI(false, !drawers.assetsPinned)
			}
		},
		toggleInspector: func() {
			if valid() {
				d.setCanvasDrawerPinnedOnUI(true, !drawers.inspectorPinned)
			}
		},
		selectAsset: func(id int64) {
			if valid() && d.lightbox == nil && d.trashConfirmation == nil && d.pinnedCanvasAssetOnUI(id) {
				d.selectCanvasAssetOnUI(id)
			}
		},
	}
	if drawers.inspectorVisible {
		actions.renderInspector = d.renderPinnedCanvasInspector
	}
	return actions
}

func renderCanvasDrawerControls(c *ui.Context, actions canvasDrawerActions, theme *ui.Theme) {
	if actions.toggleAssets == nil && actions.toggleInspector == nil {
		return
	}
	ui.Row(c).FillWidth().Padding(0, 16).Gap(6).AlignItems(ui.Center).Children(func() {
		drawerToggle(c, "Assets", actions.assetsPinned, actions.toggleAssets)
		drawerToggle(c, "Inspector", actions.inspectorPinned, actions.toggleInspector)
		if actions.narrow {
			ui.Text(c, "Widen the window to show pinned drawers.").FontSize(11).TextColor(theme.TextMuted).Wrap()
		}
	})
}

func drawerToggle(c *ui.Context, name string, pinned bool, toggle func()) {
	label := "Pin " + name
	if pinned {
		label = "Unpin " + name
	}
	if ui.Button(c, label).Checked(pinned).Disabled(toggle == nil).Clicked() && toggle != nil {
		toggle()
	}
}

func renderPinnedCanvasAssets(c *ui.Context, rows []service.LibraryRow, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	panel := ui.Column(c.Key("pinned-assets")).Width(canvasAssetsDrawerWidth).FillHeight().MinHeight(0).Padding(10).
		Background(theme.Surface).Border(1, theme.Border).Gap(8).Clip().Role(ui.RoleRegion).Label("Pinned Assets").Focusable()
	panel.Bind(actions.Drawers.assetsHandle)
	state := ui.Local(panel, actions.WorkspaceGeneration, func() pinnedAssetsState { return pinnedAssetsState{cursor: -1} })
	panel.Children(func() {
		ui.Text(c, "Assets").Role(ui.RoleHeading).FontWeight(650)
		ui.TextInput(c, &state.query).FillWidth().Label("Search pinned Assets")
		query := strings.ToLower(strings.TrimSpace(state.query))
		indices := slices.Collect(visibleAssetIndices(rows, nil, func(row service.LibraryRow) bool {
			return query == "" || strings.Contains(strings.ToLower(row.FileName), query)
		}))
		if len(indices) == 0 {
			ui.Text(c, "No matching assets.").TextColor(theme.TextMuted)
			return
		}
		state.list.Key = func(i int) any { return rows[indices[i]].ID }
		state.list.Label = func(i int) string { return rows[indices[i]].FileName }
		state.list.Selected = &state.cursor
		view := ui.List(c, &state.list, len(indices), func(i int) {
			row := rows[indices[i]]
			selected := row.ID == selectedID || slices.Contains(actions.SelectedCanvasIDs, row.ID)
			// The full Assets page and Canvas share a bounded poster scheduler.
			// Reuse cached Canvas posters without replacing its demand.
			var poster *ui.Bitmap
			if actions.CanvasPoster != nil && !row.Missing {
				poster = actions.CanvasPoster(assetPosterKey(row))
			}
			item := assetImageCard(c, row, selected, previewPane{}, poster, nil, theme, false, assetGalleryOptions{}).Checked(selected)
			if item.DoubleClicked() && actions.OpenLightbox != nil {
				actions.OpenLightbox(row.ID)
			}
			if item.Clicked() && actions.Drawers.selectAsset != nil {
				actions.Drawers.selectAsset(row.ID)
			}
		}).FillWidth().Grow(1).MinHeight(0).Label("Pinned Assets list")
		validCursor := state.cursor >= 0 && state.cursor < len(indices)
		switch {
		case validCursor && view.Submitted() && actions.OpenLightbox != nil:
			actions.OpenLightbox(rows[indices[state.cursor]].ID)
		case validCursor && view.Changed() && actions.Drawers.selectAsset != nil:
			actions.Drawers.selectAsset(rows[indices[state.cursor]].ID)
		default:
			state.cursor = slices.IndexFunc(indices, func(i int) bool { return rows[i].ID == selectedID })
		}
	})
}

func (d *Desktop) renderPinnedCanvasInspector(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c.Key("pinned-inspector")).FillWidth().Grow(2).MinHeight(0).Padding(10).Gap(8).Clip().
		Background(theme.Surface).Border(1, theme.Border).Role(ui.RoleRegion).Label("Pinned Inspector").Focusable().
		Bind(&d.canvasDrawers.inspectorHandle).Children(func() {
		ui.Text(c, "Inspector").Role(ui.RoleHeading).FontWeight(650)
		if s := d.inspector; s != nil && s.docked {
			d.renderInspectorFields(c, s)
		} else {
			ui.Text(c, "Select an asset to inspect.").TextColor(theme.TextMuted)
		}
	})
}
