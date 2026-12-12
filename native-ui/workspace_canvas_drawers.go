package nativeui

import (
	"github.com/egoist/mygo/style"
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
	assetsHandle, inspectorHandle   ui.Element
	focus                           canvasDrawerFocus
}

type canvasDrawerView struct {
	assets, inspector             bool
	assetsPinned, inspectorPinned bool
	focus                         bool
	folder                        *assetFolderView
	folderPending, folderFailed   bool
}

func (d *Desktop) canvasDrawerViewOnUI() canvasDrawerView {
	drawers := &d.canvasDrawers
	view := canvasDrawerView{assets: drawers.assetsVisible, inspector: drawers.inspectorVisible,
		assetsPinned: drawers.assetsPinned, inspectorPinned: drawers.inspectorPinned,
		focus: d.focusCanvas && !d.repoSwitcherOpen, folder: d.assetFolder}
	if view.folder != nil {
		view.folderPending, view.folderFailed = view.folder.pending, view.folder.failed
	}
	return view
}

type canvasDrawerActions struct {
	assetsVisible               bool
	assetsOwnSelection          bool
	assetsWidth, inspectorWidth *float32
	placement                   *canvasAssetsShelfView
	renderAssets                func(*WorkspaceData, workspaceActions, *ui.Theme)
	renderInspector             func([]int64)
}

func (d *Desktop) inspectorModalOnUI() bool {
	return d.inspector != nil && !d.inspector.docked
}

func (d *Desktop) canvasDrawersAvailableOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.page == canvasPage
}

func (d *Desktop) syncCanvasDrawersOnUI() {
	c := ui.Current()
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
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width := c.Size().Get().Width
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

func (d *Desktop) setCanvasDrawerOpenOnUI(inspector, open bool) bool {
	c := ui.Current()
	if !d.canvasDrawersAvailableOnUI() {
		return false
	}
	drawers := &d.canvasDrawers
	if open {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width := c.Size().Get().Width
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
	d.syncCanvasDrawersOnUI()
	return true
}

func (d *Desktop) canCloseTemporaryCanvasDrawerOnUI() bool {
	s := d.canvasDrawers
	return !d.focusCanvas && (s.inspectorVisible && !s.inspectorPinned || s.assetsVisible && !s.assetsPinned)
}

func (d *Desktop) closeTemporaryCanvasDrawerOnUI() bool {
	if !d.canCloseTemporaryCanvasDrawerOnUI() {
		return false
	}
	s := d.canvasDrawers
	return d.setCanvasDrawerOpenOnUI(s.inspectorVisible && !s.inspectorPinned, false)
}

func (d *Desktop) focusCanvasDrawerOnUI() {
	drawers := &d.canvasDrawers
	switch drawers.focus {
	case assetsDrawerFocus:
		if !drawers.assetsVisible {
			if !drawers.assetsOpen {
				drawers.focus = noCanvasDrawerFocus
			}
			return
		}
		// TODO(mygo 1.0): c.Resolve(h) is gone: keep the ui.Element itself (.Ref(&el))
		if !drawers.assetsHandle.Valid() {
			return
		}
		drawers.assetsHandle.Focus()
	case inspectorDrawerFocus:
		if !drawers.inspectorVisible {
			if !drawers.inspectorOpen {
				drawers.focus = noCanvasDrawerFocus
			}
			return
		}
		if !drawers.inspectorHandle.Valid() {
			return
		}
		drawers.inspectorHandle.Focus()
	case canvasViewportFocus:
		if d.page == canvasPage {
			d.canvasHost.Focus()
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
		renderAssets: func(data *WorkspaceData, workspace workspaceActions, theme *ui.Theme) {
			if valid() {
				d.renderCanvasAssetsNavigator(data, workspace, theme)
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

func renderCanvasDrawerOverlay(inspector bool, width *float32, content func()) {
	c := ui.Current()
	if *width == 0 {
		*width = canvasDrawerDefaultWidth
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	viewport := func() float32 { return c.Size().Get().Width }
	narrow := func() bool { return viewport() <= canvasDrawerCompactViewport }
	drawerWidth := ui.NewSignal(*width)
	shownWidth := func() float32 {
		if narrow() {
			return min(canvasDrawerMaxWidth, max(1, viewport()-2*canvasDrawerInset))
		}
		return drawerWidth.Get()
	}
	changeWidth := func(value float32) {
		*width = min(canvasDrawerMaxWidth, max(canvasDrawerMinWidth, value))
		drawerWidth.Set(*width)
	}

	// TODO(mygo 1.0): .Width(shownWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(style.Palette.Background.Alpha(.95)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	panel := ui.Column().Key(inspector).Style(style.Position(style.Absolute), style.Top(canvasDrawerInset), style.Bottom(canvasDrawerInset), style.Width(shownWidth), style.MinHeight(0), style.ZIndex(20), style.Radius(12), style.Background(style.Palette.
		Background.Alpha(.95)), style.BorderWidth(1), style.BorderColor(style.Palette.
		Border), style.FontSize(12))
	edgeLabel := "Resize Assets shelf"
	direction := float32(1)
	if inspector {
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		panel.Style(style.Right(canvasDrawerInset))
		edgeLabel, direction = "Resize Inspector shelf", -1
	} else {
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		panel.Style(style.Left(canvasDrawerInset))
	}
	panel.Children(func() {
		content()
		ui.Show(func() bool { return !narrow() }, func() {
			edge := ui.Box().Key("drawer-resize").Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Width(8), style.ZIndex(21), style.Cursor(style.CursorResizeEW)).Focusable().Label(edgeLabel).Role(ui.RoleSeparator).Orientation(ui.Vertical).
				Range(canvasDrawerMinWidth, canvasDrawerMaxWidth, func() float64 { return float64(drawerWidth.Get()) })
			if inspector {
				// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
				edge.Style(style.Left(-4))
			} else {
				// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
				edge.Style(style.Right(-4))
			}
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			edge.Style(style.Hover(style.Background(style.Palette.Selection)), style.Focused(style.Background(style.Palette.Selection)))
			var startX, startWidth float32
			edge.OnPointer(func(event ui.PointerEvent) {
				if event.Button != 0 {
					return
				}
				switch event.Kind {
				case ui.PointerPress:
					startX, startWidth = event.Window.X, drawerWidth.Peek()
				case ui.PointerMove:
					changeWidth(startWidth + (event.Window.X-startX)*direction)
				}
				return
			}).OnShortcut(0, ui.KeyHome, func() { changeWidth(canvasDrawerMinWidth) }).
				OnShortcut(0, ui.KeyEnd, func() { changeWidth(canvasDrawerMaxWidth) }).
				OnShortcut(0, ui.KeyLeft, func() { changeWidth(drawerWidth.Peek() - 8*direction) }).
				OnShortcut(0, ui.KeyRight, func() { changeWidth(drawerWidth.Peek() + 8*direction) })
			// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
			edge.Style(style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(2), style.Height(32), style.Radius(1), style.Background(style.Palette.Border))
			})
		})
	})
}

func (d *Desktop) renderCanvasDrawerHeader(inspector bool) {
	drawers := &d.canvasDrawers
	title, shortcut, pinned := "Assets", "toggle-assets", drawers.assetsPinned
	if inspector {
		title, shortcut, pinned = "Inspector", "toggle-inspector", drawers.inspectorPinned
	}

	ui.Row().Style(style.Width(style.Fill), style.Height(34), style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Text(title).Role(ui.RoleHeading).Style(style.FontSize(12), style.FontWeight(600))
		chord, _ := d.effectiveShortcut(shortcut)
		shortcutKeycaps(chord.label())
		ui.Spacer().Style(style.Grow(1))
		label := "Pin " + title + " drawer"
		if pinned {
			label = "Unpin " + title + " drawer"
		}
		pin := ui.ButtonBase().Key("pin-drawer").Label(label).Tooltip(label).Style(style.Width(32), style.Height(32), style.Radius(4)).Checked(pinned)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		pinHover := ui.NewSignal(false)
		pin.OnHover(pinHover.Set).Style(style.Hover(style.Background(style.Palette.Text.Alpha(.05))))
		pin.Draw(func(p *ui.Painter, bounds ui.Rect) {
			ink := style.Palette.Text.Alpha(.70)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if pinHover.Peek() {
				ink = style.Palette.Text
			}
			if pinned {
				ink = style.Palette.Accent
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
		pin.OnClick(func() {
			d.runOnUI(func() { d.setCanvasDrawerPinnedOnUI(inspector, !pinned) })
		})
		label = "Collapse " + title + " shelf"
		collapse := ui.ButtonBase().Key("collapse-drawer").Label(label).Tooltip(label).
			KeyShortcuts(chord.mods, chord.key).Style(style.Width(28), style.Height(28), style.Radius(4))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		collapseHover := ui.NewSignal(false)
		collapse.OnHover(collapseHover.Set).Style(style.Hover(style.Background(style.Palette.Text.Alpha(.05))))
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
			ink := style.Palette.Text.Alpha(.70)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if collapseHover.Peek() {
				ink = style.Palette.Text
			}
			p.StrokePath(&path, 1.4, ink)
		})
		collapse.OnClick(func() {
			d.runOnUI(func() { d.setCanvasDrawerOpenOnUI(inspector, false) })
		})
	})
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
}
