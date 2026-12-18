package nativeui

type assetStatusMode uint8

const (
	assetStatusActive assetStatusMode = iota
	assetStatusArchived
	assetStatusTrashed
	assetStatusAll
)

func (status assetStatusMode) valid() bool { return status <= assetStatusAll }

func (status assetStatusMode) label() string {
	if status == assetStatusAll {
		return "All statuses"
	}
	if status == assetStatusTrashed {
		return "Trash"
	}
	if status == assetStatusArchived {
		return "Archived"
	}
	return "Active"
}

func (status assetStatusMode) labelLower() string {
	if status == assetStatusAll {
		return "assets"
	}
	if status == assetStatusTrashed {
		return "trashed"
	}
	if status == assetStatusArchived {
		return "archived"
	}
	return "active"
}

func (status assetStatusMode) noun() string {
	if status == assetStatusAll {
		return "assets"
	}
	return status.labelLower() + " assets"
}

func parseAssetStatusMode(label string) (assetStatusMode, bool) {
	switch label {
	case "Active":
		return assetStatusActive, true
	case "Archived":
		return assetStatusArchived, true
	case "Trash":
		return assetStatusTrashed, true
	case "All statuses":
		return assetStatusAll, true
	default:
		return assetStatusActive, false
	}
}

func (d *Desktop) currentAssetTagCatalog() assetTagFilterCatalog {
	catalog := d.assetTagFilterCatalog
	if d.assetStatus == assetStatusActive || catalog.labels == nil {
		catalog = d.tagFilterCatalog
	}
	catalog.saved = d.savedAssetTag
	catalog.selected = d.canvasDrawers.floating.tags
	return catalog
}

func (d *Desktop) currentAssetTagKey() int {
	if d.savedAssetTag != nil {
		return savedAssetTagKey
	}
	if d.assetStatus == assetStatusActive || d.assetTagFilterCatalog.labels == nil {
		return d.tagFilterKey
	}
	return d.assetTagFilterKey
}

func (d *Desktop) selectedAssetMatchesFilters() bool {
	if d.workspace == nil || d.selectedID <= 0 {
		return false
	}
	catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
	search := newAssetSearchFilter(d.assetSearch, d.workspace.Repository.Path)
	for _, asset := range d.assetSelectionRowsOnUI() {
		if asset.ID == d.selectedID {
			if d.page == assetsPage && d.assetFolder != nil {
				return true
			}
			return d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
				catalog.matches(asset, key) && search.matches(asset)
		}
	}
	return false
}

func (d *Desktop) assetStatusAction() func(assetStatusMode) {
	action := d.assetStatusActionOnUI()
	if action == nil {
		return nil
	}
	return func(status assetStatusMode) { d.runOnUI(func() { action(status) }) }
}

func (d *Desktop) assetStatusActionOnUI() func(assetStatusMode) {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil {
		return nil
	}
	generation, workspace, statusVersion := d.generation, d.workspace, d.assetStatusVersion
	return func(status assetStatusMode) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace ||
			d.assetStatusVersion != statusVersion || !status.valid() {
			return
		}
		d.setAssetStatusOnUI(status)
	}
}

func (d *Desktop) setAssetStatusOnUI(status assetStatusMode) {
	if d.workspace == nil || !status.valid() || status == d.assetStatus {
		return
	}
	d.assetStatus = status
	d.savedAssetTag = nil
	if status == assetStatusAll {
		d.workspace.prepareAllAssetsOnUI()
	}
	d.resetAssetListSelectionOnUI()
	d.bumpPaletteContextOnUI()
	d.assetStatusVersion++
	d.filterNotice = ""
	if status == assetStatusActive {
		d.assetTagFilterCatalog = d.tagFilterCatalog
		d.assetTagFilterKey = d.tagFilterKey
		if d.assetTagFilterKey < 0 || d.assetTagFilterKey > len(d.assetTagFilterCatalog.options) {
			d.assetTagFilterKey = 0
			d.tagFilterKey = 0
		}
	} else {
		d.assetTagFilterCatalog = buildAssetTagFilterCatalog(nil)
		d.assetTagFilterKey = 0
	}
	d.requestAssetTagCatalogOnUI()
	if d.page == canvasPage {
		d.pruneDrawerAssetSelectionOnUI()
		d.rebuildAssetOrder()
		return
	}
	d.selectedID = 0
	d.selectedCanvasIDs = nil
	d.previewStatus = previewViewState{Kind: previewViewIdle}
	d.clearPreviewBitmap()
	d.rebuildAssetOrder()
	if d.preview != nil {
		d.deferUIEffect(d.preview.setSelectionForSnapshot(0, false, d.page == assetsPage, d.assetStatusVersion))
	}
}

func (d *Desktop) selectAssetActionOnUI() func(int64) {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil || d.lightbox != nil {
		return nil
	}
	generation, workspace, page := d.generation, d.workspace, d.page
	folder := d.assetFolder
	status, statusVersion := d.assetStatus, d.assetStatusVersion
	return func(id int64) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace || d.lightbox != nil ||
			d.page != page || d.assetStatus != status || d.assetStatusVersion != statusVersion || id <= 0 {
			return
		}
		if page == canvasPage {
			if workspace.Canvas == nil {
				return
			}
			for _, item := range workspace.Canvas.Images {
				if item.ID == id {
					if !d.completeCanvasConnectOnUI(d.canvasPointerScopeOnUI(), id, false) {
						d.selectCanvasAssetOnUI(id)
					}
					return
				}
			}
			return
		}
		if d.assetFolder != folder {
			return
		}
		if folder != nil {
			for _, asset := range folder.rows {
				if asset.ID == id {
					d.selectAssetOnUIWithStatus(id, false)
					return
				}
			}
			return
		}
		catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
		for _, asset := range workspace.assetSnapshot(status) {
			if asset.ID == id && d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
				catalog.matches(asset, key) {
				d.selectAssetOnUI(id)
				return
			}
		}
	}
}

func (d *Desktop) selectAsset(id int64) {
	d.runOnUI(func() { d.selectAssetOnUI(id) })
}

func (d *Desktop) selectAssetOnUI(id int64) {
	d.selectAssetOnUIWithStatus(id, true)
}

func (d *Desktop) selectCanvasAssetOnUI(id int64) {
	d.canvasDrawers.assetsActive = false
	d.selectAssetOnUIWithStatus(id, false)
}

func (d *Desktop) selectAssetOnUIWithStatus(id int64, switchToActive bool) {
	if d.modeReconciliationRequired && id > 0 {
		return
	}
	if switchToActive && id > 0 && d.workspace != nil {
		inSnapshot := false
		for _, asset := range d.workspace.assetSnapshot(d.assetStatus) {
			if asset.ID == id {
				inSnapshot = true
				break
			}
		}
		if !inSnapshot {
			for _, asset := range d.workspace.Assets {
				if asset.ID == id && d.assetStatus != assetStatusActive {
					d.setAssetStatusOnUI(assetStatusActive)
					break
				}
			}
		}
	}
	d.filterNotice = ""
	d.resetAssetListSelectionOnUI()
	hadEdges := len(d.selectedCanvasEdges) != 0
	d.selectedCanvasEdges = nil
	d.selectedCanvasIDs = nil
	d.canvasMarquee = nil
	if d.selectedID == id {
		if hadEdges {
			d.bumpPaletteContextOnUI()
		}
		return
	}
	d.selectedID = id
	d.bumpPaletteContextOnUI()
	kind := previewViewLoading
	if id == 0 {
		kind = previewViewIdle
	}
	d.previewStatus = previewViewState{Kind: kind}
	d.clearPreviewBitmap()
	if d.preview != nil {
		d.deferUIEffect(d.preview.setSelectionForSnapshot(id, d.selectedAssetIsVideo(), d.page == assetsPage, d.assetStatusVersion))
	}
}

func (d *Desktop) pairingFilterAction() func(assetPairingFilter) {
	action := d.pairingFilterActionOnUI()
	if action == nil {
		return nil
	}
	return func(filter assetPairingFilter) { d.runOnUI(func() { action(filter) }) }
}

func (d *Desktop) pairingFilterActionOnUI() func(assetPairingFilter) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation, workspace := d.generation, d.workspace
	status, statusVersion := d.assetStatus, d.assetStatusVersion
	return func(filter assetPairingFilter) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace ||
			d.assetStatus != status || d.assetStatusVersion != statusVersion || !filter.valid() {
			return
		}
		if filter != d.pairingFilter {
			d.filterNotice = ""
		}
		d.pairingFilter = filter
		d.pruneAssetListSelectionOnUI()
		d.bumpPaletteContextOnUI()
		if d.page == canvasPage {
			d.pruneDrawerAssetSelectionOnUI()
			return
		}
		if d.selectedID == 0 {
			return
		}
		catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
		for _, asset := range workspace.assetSnapshot(status) {
			if asset.ID == d.selectedID {
				if filter.matches(asset) && d.availabilityFilter.matches(asset) &&
					catalog.matches(asset, key) {
					return
				}
				d.selectAssetOnUI(0)
				return
			}
		}
		d.selectAssetOnUI(0)
	}
}

func (d *Desktop) availabilityFilterAction() func(assetAvailabilityFilter) {
	action := d.availabilityFilterActionOnUI()
	if action == nil {
		return nil
	}
	return func(filter assetAvailabilityFilter) { d.runOnUI(func() { action(filter) }) }
}

func (d *Desktop) availabilityFilterActionOnUI() func(assetAvailabilityFilter) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation, workspace := d.generation, d.workspace
	status, statusVersion := d.assetStatus, d.assetStatusVersion
	return func(filter assetAvailabilityFilter) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace ||
			d.assetStatus != status || d.assetStatusVersion != statusVersion || !filter.valid() {
			return
		}
		if filter != d.availabilityFilter {
			d.filterNotice = ""
		}
		d.availabilityFilter = filter
		d.pruneAssetListSelectionOnUI()
		d.bumpPaletteContextOnUI()
		if d.page == canvasPage {
			d.pruneDrawerAssetSelectionOnUI()
			return
		}
		if d.selectedID == 0 {
			return
		}
		catalog, key := d.currentAssetTagCatalog(), d.currentAssetTagKey()
		for _, asset := range workspace.assetSnapshot(status) {
			if asset.ID == d.selectedID {
				if d.pairingFilter.matches(asset) && filter.matches(asset) &&
					catalog.matches(asset, key) {
					return
				}
				d.selectAssetOnUI(0)
				return
			}
		}
		d.selectAssetOnUI(0)
	}
}

func (d *Desktop) tagFilterAction() func(int) {
	action := d.tagFilterActionOnUI()
	if action == nil {
		return nil
	}
	return func(key int) { d.runOnUI(func() { action(key) }) }
}

func (d *Desktop) tagFilterActionOnUI() func(int) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation, workspace := d.generation, d.workspace
	status, statusVersion, catalogRevision := d.assetStatus, d.assetStatusVersion, d.assetTagCatalogRevision
	return func(key int) {
		catalog := d.currentAssetTagCatalog()
		currentKey := d.currentAssetTagKey()
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace ||
			d.assetStatus != status || d.assetStatusVersion != statusVersion || d.assetTagCatalogRevision != catalogRevision || key < 0 || key > len(catalog.options) || key == currentKey {
			return
		}
		d.filterNotice = ""
		d.savedAssetTag = nil
		d.assetTagFilterKey = key
		if status == assetStatusActive {
			d.tagFilterKey = key
		}
		d.pruneAssetListSelectionOnUI()
		d.bumpPaletteContextOnUI()
		if d.page == canvasPage {
			d.pruneDrawerAssetSelectionOnUI()
			return
		}
		if d.selectedID == 0 {
			return
		}
		for _, asset := range workspace.assetSnapshot(status) {
			if asset.ID == d.selectedID {
				if d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
					catalog.matches(asset, key) {
					return
				}
				d.selectAssetOnUI(0)
				return
			}
		}
		d.selectAssetOnUI(0)
	}
}

func (d *Desktop) clearAssetFiltersAction() func() {
	action := d.clearAssetFiltersActionOnUI()
	if action == nil {
		return nil
	}
	return func() { d.runOnUI(action) }
}

func (d *Desktop) clearAssetFiltersActionOnUI() func() {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation, workspace := d.generation, d.workspace
	status, statusVersion := d.assetStatus, d.assetStatusVersion
	return func() {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace ||
			d.assetStatus != status || d.assetStatusVersion != statusVersion {
			return
		}
		posterScope := d.currentAssetPosterScopeOnUI()
		d.filterNotice = ""
		d.assetSearch = ""
		d.pairingFilter = pairingAll
		d.availabilityFilter = availabilityAllActive
		d.savedAssetTag = nil
		d.assetTagFilterKey = 0
		d.bumpPaletteContextOnUI()
		if d.drawerAssetsVisibleOnUI() && d.canvasPosterDemand.drawer == posterScope {
			// The same catalog expanded; keep its current validated pixels
			// until freshly painted drawer rows publish the new demand.
			d.canvasPosterDemand.drawer = d.currentAssetPosterScopeOnUI()
		}
		if status == assetStatusActive {
			d.tagFilterKey = 0
		}
		// Clearing only expands the offered rows. Keep any currently selected
		// asset and its cached preview; filter selection already clears a hidden
		// selection when it becomes hidden.
	}
}

func (d *Desktop) assetSortAction() func(assetSortOrder) {
	action := d.assetSortActionOnUI()
	if action == nil {
		return nil
	}
	return func(order assetSortOrder) { d.runOnUI(func() { action(order) }) }
}

func (d *Desktop) assetSortActionOnUI() func(assetSortOrder) {
	if d.closed || d.loading || d.workspace == nil {
		return nil
	}
	generation, workspace := d.generation, d.workspace
	status, statusVersion := d.assetStatus, d.assetStatusVersion
	return func(order assetSortOrder) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace != workspace ||
			d.assetStatus != status || d.assetStatusVersion != statusVersion || !order.valid() || order == d.assetSort {
			return
		}
		posterScope := d.currentAssetPosterScopeOnUI()
		d.assetSort = order
		d.bumpPaletteContextOnUI()
		d.rebuildAssetOrder()
		if d.canvasPosterDemand.drawer == posterScope {
			// The next paint refreshes visible bounds; rows still in view do
			// not need to drop already decoded pixels just because they moved.
			d.canvasPosterDemand.drawer = d.currentAssetPosterScopeOnUI()
		}
	}
}

func (d *Desktop) rebuildAssetOrder() {
	if d.workspace == nil {
		d.assetOrder = nil
		d.undatedAssetCount = false
		d.assetOrderStatus = d.assetStatus
		return
	}
	assets := d.workspace.assetSnapshot(d.assetStatus)
	if d.assetSort >= assetsNameAscending {
		d.assetOrder, d.undatedAssetCount = indexAssetsByName(assets, d.assetSort)
		d.assetOrderStatus = d.assetStatus
		return
	}
	d.assetOrder, d.undatedAssetCount = indexAssetsByCreatedAt(assets, d.assetSort)
	d.assetOrderStatus = d.assetStatus
}
