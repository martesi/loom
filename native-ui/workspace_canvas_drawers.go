package nativeui

import (
	"github.com/egoist/mygo/ui"
)

const (
	canvasDrawerCompactViewport = 720
)

type canvasDrawerFocus uint8

const (
	noCanvasDrawerFocus canvasDrawerFocus = iota
	canvasViewportFocus
	assetsDrawerFocus
	inspectorDrawerFocus
)

type canvasDrawerState struct {
	floating                        floatingAssetsState
	assetsPinned, inspectorPinned   bool
	assetsOpen, inspectorOpen       bool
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

func (s *canvasDrawerState) keepsAssetsOpen() bool {
	return s.assetsOpen && !s.floating.peek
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
	renderTrigger      func(func() bool)
	renderFloating     func(func())
	assetsVisible      bool
	assetsOwnSelection bool
	placement          *canvasAssetsShelfView
	renderAssets       func(*WorkspaceData, workspaceActions, *ui.Theme)
}

func (d *Desktop) inspectorModalOnUI() bool {
	return d.inspector != nil && !d.inspector.docked
}

func (d *Desktop) canvasDrawersAvailableOnUI() bool {
	return !d.closed && !d.loading && d.workspace != nil && d.page == canvasPage
}

func (d *Desktop) syncCanvasDrawersOnUI() {
	drawers := &d.canvasDrawers
	drawers.inspectorOpen = false
	reload := false
	if drawers.assetsWorkspace != d.workspace {
		reload = drawers.assetsWorkspace != nil && d.workspace != nil &&
			drawers.assetsWorkspace.Repository.Path == d.workspace.Repository.Path
		drawers.assetsWorkspace = d.workspace
		if !reload {
			drawers.assetsSelection, drawers.assetsAnchor, drawers.assetsRevealID, drawers.assetsActive = nil, 0, 0, false
		}
	}
	// Focus hides the drawers without closing the Inspector or changing pins.
	if d.focusCanvas {
		d.clearDrawerPostersOnUI()
		return
	}
	available := d.canvasDrawersAvailableOnUI()
	assetsVisible, inspectorVisible := available && drawers.assetsOpen, available && drawers.inspectorOpen
	if drawers.assetsVisible && !assetsVisible || drawers.inspectorVisible && !inspectorVisible {
		if !drawers.floating.peek && drawers.focus == noCanvasDrawerFocus && d.canvasDrawersAvailableOnUI() &&
			d.lightbox == nil && !d.settingsOpen {
			drawers.focus = canvasViewportFocus
		}
	}
	drawers.assetsVisible, drawers.inspectorVisible = assetsVisible, inspectorVisible
	if !assetsVisible {
		d.clearDrawerPostersOnUI()
	} else if reload {
		d.pruneDrawerSelectionAfterReloadOnUI()
	}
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
		drawers.floating.peek = false
		if pinned {
			drawers.focus = assetsDrawerFocus
		}
	}
	d.bumpPaletteContextOnUI()
}

func (d *Desktop) setCanvasDrawerOpenOnUI(inspector, open bool) bool {
	if inspector && open {
		return false
	}
	if !d.canvasDrawersAvailableOnUI() {
		return false
	}
	drawers := &d.canvasDrawers
	if open {
		if drawers.compact {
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
		drawers.floating.peek = false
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
	if !open && d.canvasHost.Valid() {
		d.focusCanvasDrawerOnUI()
	}
	return true
}

func (d *Desktop) canCloseTemporaryCanvasDrawerOnUI() bool {
	s := d.canvasDrawers
	return !d.focusCanvas && (s.inspectorVisible && !s.inspectorPinned || s.assetsVisible)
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
			if drawers.floating.trigger.Valid() && !d.focusCanvas {
				drawers.floating.trigger.Focus()
			} else {
				d.canvasHost.Focus()
			}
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
		renderAssets: func(data *WorkspaceData, workspace workspaceActions, theme *ui.Theme) {
			if valid() {
				d.renderCanvasAssetsNavigator(data, workspace, theme)
			}
		},
	}
	actions.renderFloating = d.renderFloatingAssets
	actions.renderTrigger = d.renderFloatingTrigger
	if drawers.assetsPlacement != nil {
		actions.placement = d.canvasAssetPlacementViewOnUI(drawers.assetsPlacement)
	}
	return actions
}
