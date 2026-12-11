package nativeui

import (
	"github.com/egoist/mygo/ui"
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
	assetsOpen, inspectorOpen       bool
	assetsFloating                  bool
	assetsPlacement                 *canvasAssetsShelfState
	assetsWorkspace                 *WorkspaceData
	assetsSelection                 []int64
	assetsAnchor                    int64
	assetsActive                    bool
	assetsVisible, inspectorVisible bool
	assetsHandle, inspectorHandle   ui.Handle
	focus                           canvasDrawerFocus
}

type canvasDrawerActions struct {
	assetsPinned, inspectorPinned bool
	assetsVisible, narrow         bool
	assetsFloating                bool
	placement                     *canvasAssetsShelfView
	closeAssets                   func()
	assetsHandle                  *ui.Handle
	toggleAssets, toggleInspector func()
	renderAssets                  func(*ui.Context, *WorkspaceData, workspaceActions, *ui.Theme)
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
	if drawers.assetsWorkspace != d.workspace {
		drawers.assetsWorkspace = d.workspace
		drawers.assetsSelection, drawers.assetsAnchor, drawers.assetsActive = nil, 0, false
	}
	// Focus hides the drawers without closing the Inspector or changing pins.
	if d.focusCanvas {
		return
	}
	width, _ := c.Size()
	wide := d.canvasDrawersAvailableOnUI() && width >= canvasDrawerMinWidth
	if wide {
		drawers.assetsFloating = false
	}
	assetsVisible := d.canvasDrawersAvailableOnUI() && drawers.assetsOpen && (wide || drawers.assetsFloating)
	inspectorVisible := wide && drawers.inspectorOpen
	if drawers.assetsVisible && !assetsVisible || drawers.inspectorVisible && !inspectorVisible {
		if d.canvasDrawersAvailableOnUI() && d.lightbox == nil && !d.settingsOpen && !d.promptLibrary.open && !d.palette.Open {
			drawers.focus = canvasViewportFocus
		}
	}
	drawers.assetsVisible, drawers.inspectorVisible = assetsVisible, inspectorVisible
	if !assetsVisible || d.currentCanvasMode() != string(workspaceToolbarEdit) {
		drawers.assetsPlacement = nil
	} else if placement := drawers.assetsPlacement; placement == nil || placement.workspace != d.workspace || placement.generation != d.generation {
		drawers.assetsPlacement = &canvasAssetsShelfState{drawer: true, workspace: d.workspace, generation: d.generation}
	}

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
		if pinned {
			drawers.inspectorOpen = true
			drawers.focus = inspectorDrawerFocus
		}
	} else {
		drawers.assetsPinned = pinned
		if pinned {
			drawers.assetsOpen = true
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
	wide := true
	if open {
		width, _ := c.Size()
		wide = width >= canvasDrawerMinWidth
		if inspector && !wide && d.inspectorScopeOnUI().path == "" {
			return false
		}
		d.focusCanvas = false
		d.canvasPointer = canvasPointerGesture{}
	}
	if inspector {
		if !open {
			if d.inspector != nil && d.inspector.busy && len(d.inspector.records) > 0 {
				return false
			}
			drawers.inspectorOpen = false
			d.closeInspectorOnUI()
		} else if !wide {
			if drawers.assetsFloating {
				drawers.assetsOpen, drawers.assetsFloating = false, false
			}
			d.openInspectorOnUI(d.inspectorScopeOnUI(), "")
		} else {
			drawers.inspectorOpen = true
			drawers.focus = inspectorDrawerFocus
		}
	} else {
		drawers.assetsOpen = open
		drawers.assetsFloating = open && !wide
		if !open {
			drawers.assetsActive = false
		}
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
		assetsPinned: drawers.assetsPinned, inspectorPinned: drawers.inspectorPinned,
		assetsVisible: drawers.assetsVisible, assetsHandle: &drawers.assetsHandle,
		assetsFloating: drawers.assetsFloating,
		closeAssets: func() {
			if valid() {
				d.setCanvasDrawerOpenOnUI(nil, false, false)
			}
		},
		narrow: drawers.assetsPinned && drawers.assetsOpen && !drawers.assetsVisible ||
			drawers.inspectorPinned && drawers.inspectorOpen && !drawers.inspectorVisible,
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

func (d *Desktop) renderPinnedCanvasInspector(c *ui.Context) {
	theme := c.Theme()
	label := "Inspector drawer"
	if d.canvasDrawers.inspectorPinned {
		label = "Pinned Inspector"
	}
	ui.Column(c.Key("pinned-inspector")).FillWidth().Grow(2).MinHeight(0).Padding(10).Gap(8).Clip().
		Background(theme.Surface).Border(1, theme.Border).Role(ui.RoleRegion).Label(label).Focusable().
		Bind(&d.canvasDrawers.inspectorHandle).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Inspector").Role(ui.RoleHeading).FontWeight(650)
			ui.Spacer(c).Grow(1)
			if ui.Button(c, "Close Inspector").Clicked() {
				d.setCanvasDrawerOpenOnUI(c, true, false)
			}
		})
		if s := d.inspector; s != nil && s.docked {
			d.renderInspectorFields(c, s)
		} else {
			ui.Text(c, "Select an asset to inspect.").TextColor(theme.TextMuted)
		}
	})
}
