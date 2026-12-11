package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

func renderAssetBrowseControls(c *ui.Context, actions workspaceActions, theme *ui.Theme, assetCount, visibleCount, pendingTrash int) {
	renderAssetFolderNavigation(c, actions, theme)
	renderAssetBrowseOptions(c, actions, theme, pendingTrash)
	renderAssetBrowseStatus(c, actions, theme, assetCount, visibleCount)
}

func renderAssetBrowseOptions(c *ui.Context, actions workspaceActions, theme *ui.Theme, pendingTrash int) {
	renderAssetSavedViews(c, actions.AssetViews, theme)
	renderPendingTrashCleanup(c, pendingTrash, actions, theme)
	if actions.SetAssetStatus != nil {
		value := actions.AssetStatus.label()
		control := ui.Select(c, &value, []string{"Active", "Archived", "All statuses", "Trash"}).
			Label("Asset status").HasPopup(ui.PopupListBox)
		if control.Changed() {
			if status, ok := parseAssetStatusMode(value); ok {
				actions.SetAssetStatus(status)
			}
		}
	}
	if actions.SetPairingFilter != nil {
		value := actions.PairingFilter.label()
		control := ui.Select(c, &value, []string{"All", "Paired", "Unpaired"}).
			Label("Asset pairing").HasPopup(ui.PopupListBox)
		if control.Changed() {
			if filter, ok := parseAssetPairingFilter(value); ok {
				actions.SetPairingFilter(filter)
			}
		}
	}
	if actions.SetAvailabilityFilter != nil {
		value := actions.AvailabilityFilter.labelFor(actions.AssetStatus)
		control := ui.Select(c, &value, []string{
			availabilityAllActive.labelFor(actions.AssetStatus),
			availabilityMissingActive.labelFor(actions.AssetStatus),
		}).
			Label("Source availability").HasPopup(ui.PopupListBox)
		if control.Changed() {
			if filter, ok := parseAssetAvailabilityFilterForStatus(value, actions.AssetStatus); ok {
				actions.SetAvailabilityFilter(filter)
			}
		}
	}
	if actions.AssetFolder == nil {
		ui.Text(c, "Availability uses the snapshot from the last repository load. File access errors count as missing.").
			FontSize(11).TextColor(theme.TextMuted).Wrap()
	}
	if actions.SetTagFilter != nil {
		value := actions.TagFilterCatalog.labelForKey(actions.TagFilterKey)
		labels := actions.TagFilterCatalog.labels
		if actions.TagFilterKey == savedAssetTagKey {
			labels = append(slices.Clone(labels), value)
		}
		control := ui.Select(c, &value, labels).
			Label("Asset tags").HasPopup(ui.PopupListBox)
		if control.Changed() {
			if key, ok := actions.TagFilterCatalog.keyForLabel(value); ok {
				actions.SetTagFilter(key)
			}
		}
	}
	if actions.ClearAssetFilters != nil && (actions.PairingFilter != pairingAll ||
		actions.AvailabilityFilter != availabilityAllActive || actions.TagFilterKey != 0 || actions.AssetSearch != "") {
		if ui.Button(c, "Clear filters").Label("Clear asset filters").Clicked() {
			actions.ClearAssetFilters()
		}
	}
	if actions.AssetFolder == nil {
		ui.Text(c, actions.TagFilterCatalog.noticeForSnapshot(actions.AssetStatus)).FontSize(11).TextColor(theme.TextMuted).Wrap()
	}
	if actions.SetAssetSort != nil {
		value := actions.AssetSort.label()
		control := ui.Select(c, &value, []string{"Newest first", "Oldest first", "Name A to Z", "Name Z to A"}).
			Label("Asset sort").HasPopup(ui.PopupListBox)
		if control.Changed() {
			if order, ok := parseAssetSortOrder(value); ok {
				actions.SetAssetSort(order)
			}
		}
	}
	if actions.AssetFolder == nil && actions.UndatedAssetCount && actions.AssetSort <= assetsOldestFirst {
		ui.Text(c, "Some timestamps are not canonical UTC values; those assets remain after dated assets in loaded order.").
			FontSize(11).TextColor(theme.TextMuted).Wrap()
	}
}

func renderAssetBrowseStatus(c *ui.Context, actions workspaceActions, theme *ui.Theme, assetCount, visibleCount int) {
	if actions.AssetFolder == nil {
		ui.Textf(c, "%d shown of %d %s", visibleCount, assetCount, actions.AssetStatus.labelLower()).
			FontSize(11).TextColor(theme.TextMuted).Wrap()
	}
	renderAssetEmptyStatus(c, actions, theme, assetCount, visibleCount)
}

func renderAssetEmptyStatus(c *ui.Context, actions workspaceActions, theme *ui.Theme, assetCount, visibleCount int) {
	if actions.AssetFolder != nil {
		if !actions.AssetFolder.pending && !actions.AssetFolder.failed && assetCount == 0 {
			ui.Text(c, "No image assets in this folder.").TextColor(theme.TextMuted).Wrap()
		}
	} else if visibleCount == 0 && assetCount == 0 {
		if actions.AssetStatus == assetStatusTrashed {
			ui.Text(c, "Trash is empty.").Padding(12).TextColor(theme.TextMuted).Wrap()
		} else if actions.AssetStatus == assetStatusArchived {
			ui.Text(c, "No archived assets in this repository.").Padding(12).TextColor(theme.TextMuted).Wrap()
		} else {
			ui.Text(c, "No image assets in this repository.").Padding(12).TextColor(theme.TextMuted).Wrap()
		}
	} else if visibleCount == 0 {
		message := "No " + actions.AssetStatus.noun() + " match these filters."
		if actions.AssetSearch != "" {
			message = "No " + actions.AssetStatus.noun() + " match this search."
		} else if actions.AvailabilityFilter == availabilityMissingActive &&
			actions.TagFilterKey == 0 && actions.PairingFilter == pairingAll {
			message = "No missing " + actions.AssetStatus.noun() + " in this repository."
		} else if actions.AvailabilityFilter == availabilityAllActive &&
			actions.TagFilterKey != 0 && actions.PairingFilter == pairingAll {
			message = "No " + actions.AssetStatus.noun() + " carry this tag."
		} else if actions.AvailabilityFilter == availabilityAllActive &&
			actions.TagFilterKey == 0 && actions.PairingFilter == pairingPaired {
			if actions.AssetStatus == assetStatusArchived {
				message = "No paired archived assets in this repository."
			} else {
				message = "No paired assets in this repository."
			}
		} else if actions.AvailabilityFilter == availabilityAllActive &&
			actions.TagFilterKey == 0 && actions.PairingFilter == pairingUnpaired {
			if actions.AssetStatus == assetStatusArchived {
				message = "No unpaired archived assets in this repository."
			} else {
				message = "No unpaired assets in this repository."
			}
		}
		ui.Text(c, message).Padding(12).TextColor(theme.TextMuted).Wrap()
	}
}
