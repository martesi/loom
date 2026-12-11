package nativeui

import (
	"iter"
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) clickAssetListRowActionOnUI() func(int64, ui.Modifiers) {
	if d.page != assetsPage || d.closed || d.loading || d.workspace == nil || d.modeReconciliationRequired || d.lightbox != nil {
		return nil
	}
	workspace, folder, generation := d.workspace, d.assetFolder, d.generation
	statusVersion, revision := d.assetStatusVersion, d.paletteContextRevision
	return func(id int64, mods ui.Modifiers) {
		if d.page != assetsPage || d.closed || d.loading || d.lightbox != nil || d.modeReconciliationRequired || id <= 0 ||
			d.workspace != workspace || d.assetFolder != folder || d.generation != generation ||
			d.assetStatusVersion != statusVersion || d.paletteContextRevision != revision {
			return
		}
		d.clickAssetListRowOnUI(id, mods)
	}
}

func (d *Desktop) clickAssetListRowOnUI(id int64, mods ui.Modifiers) {
	visible := d.currentVisibleAssetIDsOnUI()
	var current []int64
	if mods&(ui.Ctrl|ui.Super) != 0 {
		current = d.visibleAssetListSelectionOnUI(visible)
	}
	selection, anchor, valid := assetRowSelection(visible, current, d.assetSelectionAnchor, id, mods)
	if valid {
		d.setAssetListSelectionOnUI(selection, anchor)
	}
}

func assetRowSelection(visible, current []int64, anchor, id int64, mods ui.Modifiers) ([]int64, int64, bool) {
	index := slices.Index(visible, id)
	if index < 0 {
		return nil, anchor, false
	}
	shift := mods&ui.Shift != 0
	selection := []int64{id}
	if a := slices.Index(visible, anchor); shift && a >= 0 {
		selection = slices.Clone(visible[min(a, index) : max(a, index)+1])
	} else if mods&(ui.Ctrl|ui.Super) != 0 {
		current = slices.Clone(current)
		if i := slices.Index(current, id); i >= 0 {
			selection = slices.Delete(current, i, i+1)
		} else {
			selection = append(current, id)
		}
	}
	if !shift {
		anchor = id
	}
	return selection, anchor, true
}

func (d *Desktop) setAssetListSelectionOnUI(ids []int64, anchor int64) {
	previous, canvasExtras := d.selectedID, len(d.selectedCanvasIDs)
	extras := d.selectedAssetIDs
	var primary int64
	var nextExtras []int64
	if len(ids) > 0 {
		primary = ids[0]
		nextExtras = slices.Clone(ids[1:])
	}
	d.selectAssetOnUIWithStatus(primary, false)
	d.selectedAssetIDs, d.assetSelectionAnchor = nextExtras, anchor
	if previous == primary && (canvasExtras > 0 || !slices.Equal(extras, nextExtras)) {
		d.bumpPaletteContextOnUI()
	}
}

func (d *Desktop) resetAssetListSelectionOnUI() {
	d.selectedAssetIDs = nil
	d.assetSelectionAnchor = 0
}

// Single-target commands must not act on the first row of an Assets set.
func (d *Desktop) hasMultipleAssetListRowsOnUI() bool {
	return d.page == assetsPage && len(d.selectedAssetIDs) > 0
}

func (d *Desktop) hasAssetListSelectionOnUI() bool {
	return d.assetSelectionAnchor != 0 || len(d.selectedAssetIDs) != 0
}

func (d *Desktop) pruneAssetListSelectionOnUI() {
	if d.page != assetsPage || d.workspace == nil || !d.hasAssetListSelectionOnUI() {
		return
	}
	visible := d.currentVisibleAssetIDsOnUI()
	current := d.visibleAssetListSelectionOnUI(visible)
	if d.selectedID != 0 && len(current) != 1+len(d.selectedAssetIDs) {
		d.setAssetListSelectionOnUI(current, d.assetSelectionAnchor)
	}
}

func (d *Desktop) visibleAssetListSelectionOnUI(visible []int64) []int64 {
	selection := append([]int64{d.selectedID}, d.selectedAssetIDs...)
	if len(selection) == 1 {
		if slices.Contains(visible, d.selectedID) {
			return selection
		}
		return nil
	}
	shown := make(map[int64]bool, len(visible))
	for _, id := range visible {
		shown[id] = true
	}
	return slices.DeleteFunc(selection, func(id int64) bool { return !shown[id] })
}

func (d *Desktop) currentVisibleAssetIDsOnUI() []int64 {
	rows := d.assetSelectionRowsOnUI()
	catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
	var order []int
	if d.assetFolder == nil && d.assetOrderStatus == d.assetStatus {
		order = d.assetOrder
	}
	search := newAssetSearchFilter(d.assetSearch, d.workspace.Repository.Path)
	indices := visibleAssetIndices(rows, order, func(row service.LibraryRow) bool {
		return d.assetFolder != nil || d.pairingFilter.matches(row) && d.availabilityFilter.matches(row) && catalog.matches(row, key) && search.matches(row)
	})
	var ids []int64
	for index := range indices {
		ids = append(ids, rows[index].ID)
	}
	return ids
}

func visibleAssetIndices(rows []service.LibraryRow, order []int, include func(service.LibraryRow) bool) iter.Seq[int] {
	return func(yield func(int) bool) {
		for index := range rows {
			if len(order) == len(rows) {
				index = order[index]
			}
			if include(rows[index]) && !yield(index) {
				return
			}
		}
	}
}

func (d *Desktop) changePage(page workspacePage) {
	d.runOnUI(func() { d.changePageOnUI(page) })
}

func (d *Desktop) changePageOnUI(page workspacePage) {
	if d.page != page {
		d.focusCanvas = false
		d.resetAssetListSelectionOnUI()
		d.canvasAssetsShelf = nil
		d.clearPostersOnUI()
		d.selectedCanvasEdges = nil
		d.canvasPointer = canvasPointerGesture{}
		d.bumpPaletteContextOnUI()
	}
	d.page = page
	if page == assetsPage && d.selectedID > 0 {
		if !d.selectedAssetMatchesFilters() {
			d.selectAssetOnUI(0)
		} else {
			d.previewStatus = previewViewState{Kind: previewViewLoading}
		}
	}
	if d.preview != nil {
		d.deferUIEffect(d.preview.setSelectionForSnapshot(d.selectedID, d.selectedAssetIsVideo(), page == assetsPage, d.assetStatusVersion))
	}
}
