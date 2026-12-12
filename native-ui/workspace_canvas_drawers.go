package nativeui

import (
	"github.com/egoist/mygo/ui"
)

const (
	canvasDrawerDefaultWidth    = 320
	canvasDrawerMinWidth        = 240
	canvasDrawerMaxWidth        = 480
	canvasDrawerCompactViewport = 720
	canvasDrawerInset           = 12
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
	assetsOpen, inspectorOpen       bool
	assetsWidth, inspectorWidth     float32
	compact                         bool
	assetsPlacement                 *canvasAssetsShelfState
	assetsWorkspace                 *WorkspaceData
	assetsSelection                 []int64
	assetsAnchor, assetsRevealID    int64
	assetsActive                    bool
	assetsVisible, inspectorVisible bool
	assetsHandle, inspectorHandle   ui.Handle
	focus                           canvasDrawerFocus
}

type canvasDrawerActions struct {
	assetsVisible               bool
	assetsOwnSelection          bool
	assetsWidth, inspectorWidth *float32
	placement                   *canvasAssetsShelfView
	renderAssets                func(*ui.Context, *WorkspaceData, workspaceActions, *ui.Theme)
	renderInspector             func(*ui.Context, []int64)
}

func (d *Desktop) inspectorModalOnUI() bool {
	return d.inspector != nil && !d.inspector.docked
}

func (d *Desktop) canvasDrawersAvailableOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.page == canvasPage
}

func (d *Desktop) syncCanvasDrawersOnUI(c *ui.Context) {
	drawers := &d.canvasDrawers
	if drawers.assetsWorkspace != d.workspace {
		sameRepository := drawers.assetsWorkspace != nil && d.workspace != nil &&
			drawers.assetsWorkspace.Repository.Path == d.workspace.Repository.Path
		drawers.assetsWorkspace = d.workspace
		if sameRepository {
			d.pruneDrawerSelectionAfterReloadOnUI()
		} else {
			drawers.assetsSelection, drawers.assetsAnchor, drawers.assetsRevealID, drawers.assetsActive = nil, 0, 0, false
		}
	}
	// Focus hides the drawers without closing the Inspector or changing pins.
	if d.focusCanvas {
		return
	}
	width, _ := c.Size()
	drawers.compact = width <= canvasDrawerCompactViewport
	available := d.canvasDrawersAvailableOnUI()
	assetsVisible, inspectorVisible := available && drawers.assetsOpen, available && drawers.inspectorOpen
	if drawers.assetsVisible && !assetsVisible || drawers.inspectorVisible && !inspectorVisible {
		if drawers.focus == noCanvasDrawerFocus && d.canvasDrawersAvailableOnUI() &&
			d.lightbox == nil && !d.settingsOpen && !d.promptLibrary.open && !d.palette.Open {
			drawers.focus = canvasViewportFocus
		}
	}
	drawers.assetsVisible, drawers.inspectorVisible = assetsVisible, inspectorVisible
	if !assetsVisible || d.currentCanvasMode() != string(workspaceToolbarEdit) {
		drawers.assetsPlacement = nil
	} else if placement := drawers.assetsPlacement; placement == nil || placement.workspace != d.workspace || placement.generation != d.generation {
		drawers.assetsPlacement = &canvasAssetsShelfState{workspace: d.workspace, generation: d.generation}
	}

	if !inspectorVisible {
		if (!available || !drawers.inspectorOpen) && d.inspector != nil && d.inspector.docked {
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
		if !drawers.inspectorOpen {
			return
		}
		drawers.inspectorPinned = pinned
		if pinned {
			drawers.focus = inspectorDrawerFocus
		}
	} else {
		if !drawers.assetsOpen {
			return
		}
		drawers.assetsPinned = pinned
		if pinned {
			drawers.focus = assetsDrawerFocus
		}
	}
	d.bumpPaletteContextOnUI()
}

func (d *Desktop) setCanvasDrawerOpenOnUI(c *ui.Context, inspector, open bool) bool {
	if !d.canvasDrawersAvailableOnUI() {
		return false
	}
	drawers := &d.canvasDrawers
	if open {
		width, _ := c.Size()
		if width <= canvasDrawerCompactViewport {
			if inspector {
				// At this width the drawers cannot coexist, but Inspector still
				// reads the selection from the drawer that just closed.
				drawers.assetsOpen = false
			} else {
				if d.inspector != nil && d.inspector.busy {
					return false
				}
				drawers.inspectorOpen = false
				d.closeInspectorOnUI()
			}
		}
		d.focusCanvas = false
		d.canvasPointer = canvasPointerGesture{}
	}
	if inspector {
		if !open && d.inspector != nil && d.inspector.busy && len(d.inspector.records) > 0 {
			return false
		}
		drawers.inspectorOpen = open
		if open {
			drawers.focus = inspectorDrawerFocus
		} else {
			d.closeInspectorOnUI()
		}
	} else {
		drawers.assetsOpen = open
		if open {
			drawers.focus = assetsDrawerFocus
		}
	}
	if !open {
		drawers.focus = canvasViewportFocus
	}
	d.bumpPaletteContextOnUI()
	return true
}

func (d *Desktop) canCloseTemporaryCanvasDrawerOnUI() bool {
	s := d.canvasDrawers
	return !d.focusCanvas && (s.inspectorVisible && !s.inspectorPinned || s.assetsVisible && !s.assetsPinned)
}

func (d *Desktop) closeTemporaryCanvasDrawerOnUI(c *ui.Context) bool {
	if !d.canCloseTemporaryCanvasDrawerOnUI() {
		return false
	}
	s := d.canvasDrawers
	return d.setCanvasDrawerOpenOnUI(c, s.inspectorVisible && !s.inspectorPinned, false)
}

func (d *Desktop) focusCanvasDrawerOnUI(c *ui.Context) {
	drawers := &d.canvasDrawers
	switch drawers.focus {
	case assetsDrawerFocus:
		if !drawers.assetsVisible {
			if !drawers.assetsOpen {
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
			if !drawers.inspectorOpen {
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
		assetsVisible:      drawers.assetsVisible,
		assetsOwnSelection: d.canvasSelectionUsesAssetsOnUI(),
		assetsWidth:        &drawers.assetsWidth, inspectorWidth: &drawers.inspectorWidth,
		renderAssets: func(c *ui.Context, data *WorkspaceData, workspace workspaceActions, theme *ui.Theme) {
			if valid() {
				d.renderCanvasAssetsNavigator(c, data, workspace, theme)
			}
		},
	}
	if drawers.assetsPlacement != nil {
		actions.placement = d.canvasAssetPlacementViewOnUI(drawers.assetsPlacement)
	}
	if drawers.inspectorVisible {
		actions.renderInspector = d.renderPinnedCanvasInspector
	}
	return actions
}

func renderCanvasDrawerOverlay(c *ui.Context, inspector bool, width *float32, content func()) {
	if *width == 0 {
		*width = canvasDrawerDefaultWidth
	}
	viewport, _ := c.Size()
	narrow := viewport <= canvasDrawerCompactViewport
	shownWidth := *width
	if narrow {
		shownWidth = min(canvasDrawerMaxWidth, max(1, viewport-2*canvasDrawerInset))
	}
	theme := c.Theme()
	panel := ui.Column(c.Key(inspector)).Absolute().Top(canvasDrawerInset).Bottom(canvasDrawerInset).
		Width(shownWidth).MinHeight(0).ZIndex(20).Radius(12).Background(theme.Background.Alpha(.95)).Border(1, theme.Border).FontSize(12)
	edgeLabel := "Resize Assets shelf"
	direction := float32(1)
	if inspector {
		panel.Right(canvasDrawerInset)
		edgeLabel, direction = "Resize Inspector shelf", -1
	} else {
		panel.Left(canvasDrawerInset)
	}
	panel.Children(func() {
		content()
		if narrow {
			return
		}
		edge := ui.Box(c.Key("drawer-resize")).Absolute().Top(0).Bottom(0).Width(8).
			ZIndex(21).Focusable().Label(edgeLabel).Role(ui.RoleSeparator).Orientation(ui.Vertical).
			Range(canvasDrawerMinWidth, canvasDrawerMaxWidth, float64(*width)).Cursor(ui.CursorResizeEW)
		if inspector {
			edge.Left(-4)
		} else {
			edge.Right(-4)
		}
		if edge.Hovered() || edge.Focused() {
			edge.Background(theme.Selection)
		}
		if dx, _, ok := edge.Dragged(); ok && dx != 0 {
			*width = min(canvasDrawerMaxWidth, max(canvasDrawerMinWidth, *width+dx*direction))
		}
		if edge.Focused() {
			switch {
			case edge.Shortcut(0, ui.KeyHome):
				*width = canvasDrawerMinWidth
			case edge.Shortcut(0, ui.KeyEnd):
				*width = canvasDrawerMaxWidth
			case edge.Shortcut(0, ui.KeyLeft):
				*width = max(canvasDrawerMinWidth, min(canvasDrawerMaxWidth, *width-8*direction))
			case edge.Shortcut(0, ui.KeyRight):
				*width = max(canvasDrawerMinWidth, min(canvasDrawerMaxWidth, *width+8*direction))
			}
		}
		edge.Center().Children(func() {
			ui.Box(c).Width(2).Height(32).Radius(1).Background(theme.Border)
		})
	})
}

func (d *Desktop) renderCanvasDrawerHeader(c *ui.Context, inspector bool) {
	drawers := &d.canvasDrawers
	title, shortcut, pinned := "Assets", "toggle-assets", drawers.assetsPinned
	if inspector {
		title, shortcut, pinned = "Inspector", "toggle-inspector", drawers.inspectorPinned
	}
	theme := c.Theme()
	ui.Row(c).FillWidth().Height(34).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Role(ui.RoleHeading).FontSize(12).FontWeight(600)
		chord, _ := d.effectiveShortcut(shortcut)
		shortcutKeycaps(c, chord.label())
		ui.Spacer(c).Grow(1)
		label := "Pin " + title + " drawer"
		if pinned {
			label = "Unpin " + title + " drawer"
		}
		pin := ui.ButtonBase(c.Key("pin-drawer")).Label(label).Tooltip(label).Size(32, 32).Radius(4).Checked(pinned)
		if pin.Hovered() {
			pin.Background(theme.Text.Alpha(.05))
		}
		pin.Draw(func(p *ui.Painter, bounds ui.Rect) {
			ink := theme.Text.Alpha(.70)
			if pin.Hovered() {
				ink = theme.Text
			}
			if pinned {
				ink = theme.Accent
			}
			cx, cy := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
			var path ui.Path
			path.MoveTo(cx-4, cy-6)
			path.LineTo(cx+4, cy-6)
			path.MoveTo(cx-3, cy-6)
			path.LineTo(cx-2, cy)
			path.LineTo(cx-5, cy+2)
			path.LineTo(cx+5, cy+2)
			path.LineTo(cx+2, cy)
			path.LineTo(cx+3, cy-6)
			path.MoveTo(cx, cy+2)
			path.LineTo(cx, cy+7)
			p.StrokePath(&path, 1.4, ink)
		})
		if pin.Clicked() {
			d.setCanvasDrawerPinnedOnUI(inspector, !pinned)
		}
		label = "Collapse " + title + " shelf"
		collapse := ui.ButtonBase(c.Key("collapse-drawer")).Label(label).Tooltip(label).
			KeyShortcuts(chord.mods, chord.key).Size(28, 28).Radius(4)
		if collapse.Hovered() {
			collapse.Background(theme.Text.Alpha(.05))
		}
		collapse.Draw(func(p *ui.Painter, bounds ui.Rect) {
			direction := float32(1)
			if inspector {
				direction = -1
			}
			cx, cy := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
			var path ui.Path
			path.MoveTo(cx+2*direction, cy-5)
			path.LineTo(cx-3*direction, cy)
			path.LineTo(cx+2*direction, cy+5)
			ink := theme.Text.Alpha(.70)
			if collapse.Hovered() {
				ink = theme.Text
			}
			p.StrokePath(&path, 1.4, ink)
		})
		if collapse.Clicked() {
			d.setCanvasDrawerOpenOnUI(c, inspector, false)
		}
	})
	ui.Box(c).FillWidth().Height(1).Background(theme.Border)
}
