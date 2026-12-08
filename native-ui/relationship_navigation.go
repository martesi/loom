package nativeui

import (
	"fmt"
	"strings"
)

func (d *Desktop) relationshipNavigationAction() func(int64) {
	action := d.relationshipNavigationActionOnUI()
	if action == nil {
		return nil
	}
	return func(id int64) { d.runOnUI(func() { action(id) }) }
}

func (d *Desktop) relationshipNavigationActionOnUI() func(int64) {
	if d.closed || d.loading || d.modeReconciliationRequired || d.workspace == nil || d.workspace.Canvas == nil {
		return nil
	}
	generation := d.generation
	workspace := d.workspace
	repositoryPath := workspace.Repository.Path
	selectedID := d.selectedID
	if selectedID <= 0 {
		return nil
	}
	if _, selected := workspace.relations.endpoints[selectedID]; !selected {
		return nil
	}
	return func(id int64) {
		if !d.isCurrent(generation) || d.closed || d.loading || d.workspace == nil ||
			d.workspace != workspace || d.workspace.Repository.Path != repositoryPath ||
			d.selectedID != selectedID || id <= 0 {
			return
		}
		asset, active := d.workspace.relations.active[id]
		if !active {
			return
		}
		var clearedFilters []string
		if !d.pairingFilter.matches(asset) {
			d.pairingFilter = pairingAll
			clearedFilters = append(clearedFilters, "Pairing")
		}
		if !d.availabilityFilter.matches(asset) {
			d.availabilityFilter = availabilityAllActive
			clearedFilters = append(clearedFilters, "Source availability")
		}
		if !d.tagFilterCatalog.matches(asset, d.tagFilterKey) {
			d.tagFilterKey = 0
			clearedFilters = append(clearedFilters, "Asset tags")
		}
		// Cancel any preview inherited from the previous Assets selection before
		// switching the page. A late result must not briefly restore that image.
		d.resetAssetFolderOnUI()
		d.selectAssetOnUI(0)
		d.changePageOnUI(assetsPage)
		d.selectAssetOnUI(id)
		d.filterNotice = relationshipFilterNotice(clearedFilters)
	}
}

func relationshipFilterNotice(filters []string) string {
	if len(filters) == 0 {
		return ""
	}
	return fmt.Sprintf("Cleared incompatible %s filters to show the related asset.", strings.Join(filters, ", "))
}
