package nativeui

func (d *Desktop) selectedAssetMatchesFilters() bool {
	if d.workspace == nil || d.selectedID <= 0 {
		return false
	}
	for i := range d.workspace.Assets {
		asset := d.workspace.Assets[i]
		if asset.ID == d.selectedID {
			return d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
				d.tagFilterCatalog.matches(asset, d.tagFilterKey)
		}
	}
	return false
}

func (d *Desktop) selectAsset(id int64) {
	d.runOnUI(func() { d.selectAssetOnUI(id) })
}

func (d *Desktop) selectAssetOnUI(id int64) {
	d.filterNotice = ""
	if d.selectedID == id {
		return
	}
	d.selectedID = id
	kind := previewViewLoading
	if id == 0 {
		kind = previewViewIdle
	}
	d.previewStatus = previewViewState{Kind: kind}
	d.clearPreviewBitmap()
	if d.preview != nil {
		d.deferUIEffect(d.preview.setSelection(id, d.selectedAssetIsVideo(), d.page == assetsPage))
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
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(filter assetPairingFilter) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || !filter.valid() {
			return
		}
		if filter != d.pairingFilter {
			d.filterNotice = ""
		}
		d.pairingFilter = filter
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if filter.matches(asset) && d.availabilityFilter.matches(asset) &&
					d.tagFilterCatalog.matches(asset, d.tagFilterKey) {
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
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(filter assetAvailabilityFilter) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || !filter.valid() {
			return
		}
		if filter != d.availabilityFilter {
			d.filterNotice = ""
		}
		d.availabilityFilter = filter
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if d.pairingFilter.matches(asset) && filter.matches(asset) &&
					d.tagFilterCatalog.matches(asset, d.tagFilterKey) {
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
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(key int) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || key < 0 || key > len(d.tagFilterCatalog.options) || key == d.tagFilterKey {
			return
		}
		d.filterNotice = ""
		d.tagFilterKey = key
		if d.selectedID == 0 {
			return
		}
		for i := range d.workspace.Assets {
			asset := d.workspace.Assets[i]
			if asset.ID == d.selectedID {
				if d.pairingFilter.matches(asset) && d.availabilityFilter.matches(asset) &&
					d.tagFilterCatalog.matches(asset, key) {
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
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func() {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath {
			return
		}
		d.filterNotice = ""
		d.pairingFilter = pairingAll
		d.availabilityFilter = availabilityAllActive
		d.tagFilterKey = 0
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
	generation := d.generation
	repositoryPath := d.workspace.Repository.Path
	return func(order assetSortOrder) {
		if !d.isCurrent(generation) || d.loading || d.workspace == nil ||
			d.workspace.Repository.Path != repositoryPath || !order.valid() || order == d.assetSort {
			return
		}
		d.assetSort = order
		d.rebuildAssetOrder()
	}
}

func (d *Desktop) rebuildAssetOrder() {
	if d.workspace == nil {
		d.assetOrder = nil
		d.undatedAssetCount = false
		return
	}
	if d.assetSort >= assetsNameAscending {
		d.assetOrder, d.undatedAssetCount = indexAssetsByName(d.workspace.Assets, d.assetSort)
		return
	}
	d.assetOrder, d.undatedAssetCount = indexAssetsByCreatedAt(d.workspace.Assets, d.assetSort)
}
