package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type canvasAssetsShelfState struct {
	drawer        bool
	workspace     *WorkspaceData
	generation    uint64
	selected      []int64
	anchor        int64
	press         *canvasShelfAssetPress
	release       *canvasShelfPlacement
	dropAmbiguous bool
}

type canvasAssetsShelfView struct {
	selected []int64
	click    func(int64, ui.Modifiers)
	close    func()
	bindDrag func(ui.Element, service.LibraryRow)
	observe  func(ui.InputEvent, service.Viewport)
	drop     func(canvasShelfAssetSource)
}

func (d *Desktop) currentCanvasAssetsShelfOnUI() *canvasAssetsShelfState {
	shelf := d.canvasAssetsShelf
	if shelf != nil && (d.page != canvasPage || d.workspace != shelf.workspace || d.generation != shelf.generation ||
		normalizeCanvasMode(d.workspace.Mode) != string(workspaceToolbarEdit)) {
		d.canvasAssetsShelf = nil
		return nil
	}
	return shelf
}

func (d *Desktop) canvasAssetsShelfAvailableOnUI() bool {
	scope := d.canvasPointerScopeOnUI()
	return scope.canvas != nil && normalizeCanvasMode(scope.mode) == string(workspaceToolbarEdit) &&
		d.trashConfirmation == nil && d.folderCreate == nil && !d.mediaPickerPending && d.canvasPointer.scope.workspace == nil
}

func (d *Desktop) toggleCanvasAssetsShelfActionOnUI() func() {
	if !d.canvasAssetsShelfAvailableOnUI() {
		return nil
	}
	workspace, generation, contextRevision := d.workspace, d.generation, d.paletteContextRevision
	shelf := d.currentCanvasAssetsShelfOnUI()
	return func() {
		if workspace != d.workspace || generation != d.generation || contextRevision != d.paletteContextRevision ||
			shelf != d.currentCanvasAssetsShelfOnUI() || !d.canvasAssetsShelfAvailableOnUI() {
			return
		}
		if shelf != nil {
			d.canvasAssetsShelf = nil
		} else {
			d.canvasAssetsShelf = &canvasAssetsShelfState{workspace: workspace, generation: generation}
		}
		d.bumpPaletteContextOnUI()
	}
}

func (d *Desktop) canvasAssetsShelfViewOnUI() *canvasAssetsShelfView {
	shelf := d.currentCanvasAssetsShelfOnUI()
	if shelf == nil {
		return nil
	}
	contextRevision := d.paletteContextRevision
	ready := func() bool {
		return contextRevision == d.paletteContextRevision && shelf == d.currentCanvasAssetsShelfOnUI() && d.canvasAssetsShelfAvailableOnUI()
	}
	view := d.canvasAssetPlacementViewOnUI(shelf)
	view.selected = shelf.selected
	view.close = func() {
		if ready() {
			d.canvasAssetsShelf = nil
			d.bumpPaletteContextOnUI()
		}
	}
	view.click = func(id int64, mods ui.Modifiers) {
		if !ready() {
			return
		}
		var visible []int64
		for _, row := range d.workspace.Assets {
			visible = append(visible, row.ID)
		}
		current := slices.DeleteFunc(slices.Clone(shelf.selected), func(id int64) bool { return !slices.Contains(visible, id) })
		if selected, anchor, valid := assetRowSelection(visible, current, shelf.anchor, id, mods); valid {
			shelf.selected, shelf.anchor = selected, anchor
		}
	}
	return view
}

func (d *Desktop) canvasAssetPlacementViewOnUI(shelf *canvasAssetsShelfState) *canvasAssetsShelfView {
	return &canvasAssetsShelfView{
		bindDrag: func(row ui.Element, asset service.LibraryRow) { d.bindCanvasShelfAssetDragOnUI(shelf, row, asset) },
		observe: func(event ui.InputEvent, painted service.Viewport) {
			d.captureCanvasShelfRelease(shelf, event, painted)
		},
		drop: func(source canvasShelfAssetSource) { d.dropCanvasShelfAssetsOnUI(shelf, source) },
	}
}

func renderCanvasAssetsShelf(c *ui.Context, rows []service.LibraryRow, shelf *canvasAssetsShelfView, theme *ui.Theme) {
	width, _ := c.Size()
	// Paint as an opaque sibling of the Canvas host. Its bounds take hits;
	// unlike a flex child, the shelf does not change the Canvas viewport.
	ui.Box(c).Absolute().Left(8).Top(8).Bottom(8).Width(min(280, max(40, width*0.45))).Clip().Background(theme.Surface).
		Border(1, theme.Border).Role(ui.RoleRegion).Label("Canvas Assets shelf").Children(func() {
		ui.Column(c).Fill().Padding(8).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Assets").Role(ui.RoleHeading).Grow(1).MinWidth(0).SingleLine()
				if ui.Button(c, "Close shelf").Label("Close Assets shelf").Clicked() {
					shelf.close()
				}
			})
			ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					visible := visibleAssetIndices(rows, nil, func(service.LibraryRow) bool { return true })
					renderAssetListRows(c, rows, visible, 0, workspaceActions{
						SelectedAssetIDs: shelf.selected, ClickAssetListRow: shelf.click, AssetRowDrag: shelf.bindDrag,
					}, theme, previewPane{}, nil)
				})
			})
		})
	})
}
