package nativeui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderAssetBrowseControls(actions workspaceActions, theme *ui.Theme, assetCount, visibleCount, pendingTrash int) {
	renderAssetFolderNavigation(actions, theme)
	renderAssetBrowseOptions(actions, theme, pendingTrash)
	renderAssetBrowseStatus(actions, theme, assetCount, visibleCount)
}

func renderAssetBrowseOptions(actions workspaceActions, theme *ui.Theme, pendingTrash int) {
	renderAssetSavedViews(actions.AssetViews, theme)
	renderPendingTrashCleanup(pendingTrash, actions, theme)
	if actions.SetAssetStatus != nil {
		value := actions.AssetStatus.label()
		selected := ui.NewSignal(value)
		ui.Select(selected, []string{"Active", "Archived", "All statuses", "Trash"}).
			Label("Asset status").HasPopup(ui.PopupListBox).OnChange(func() {
			if status, ok := parseAssetStatusMode(selected.Get()); ok {
				actions.SetAssetStatus(status)
			}
		})
	}
	if actions.SetPairingFilter != nil {
		value := actions.PairingFilter.label()
		selected := ui.NewSignal(value)
		ui.Select(selected, []string{"All", "Paired", "Unpaired"}).
			Label("Asset pairing").HasPopup(ui.PopupListBox).OnChange(func() {
			if filter, ok := parseAssetPairingFilter(selected.Get()); ok {
				actions.SetPairingFilter(filter)
			}
		})
	}
	if actions.SetAvailabilityFilter != nil {
		value := actions.AvailabilityFilter.labelFor(actions.AssetStatus)
		selected := ui.NewSignal(value)
		ui.Select(selected, []string{
			availabilityAllActive.labelFor(actions.AssetStatus),
			availabilityMissingActive.labelFor(actions.AssetStatus),
		}).
			Label("Source availability").HasPopup(ui.PopupListBox).OnChange(func() {
			if filter, ok := parseAssetAvailabilityFilterForStatus(selected.Get(), actions.AssetStatus); ok {
				actions.SetAvailabilityFilter(filter)
			}
		})
	}
	if actions.AssetFolder == nil {
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Availability uses the snapshot from the last repository load. File access errors count as missing.").
			Style(s.FontSize(11), s.TextColor(theme.TextMuted))
	}
	if actions.SetTagFilter != nil {
		value := actions.TagFilterCatalog.labelForKey(actions.TagFilterKey)
		labels := actions.TagFilterCatalog.labels
		if actions.TagFilterKey == savedAssetTagKey {
			labels = append(slices.Clone(labels), value)
		}
		selected := ui.NewSignal(value)
		ui.Select(selected, labels).
			Label("Asset tags").HasPopup(ui.PopupListBox).OnChange(func() {
			if key, ok := actions.TagFilterCatalog.keyForLabel(selected.Get()); ok {
				actions.SetTagFilter(key)
			}
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if actions.ClearAssetFilters != nil && (actions.PairingFilter != pairingAll ||
		actions.AvailabilityFilter != availabilityAllActive || actions.TagFilterKey != 0 || actions.AssetSearch != "") {
		ui.Button("Clear filters").Label("Clear asset filters").OnClick(func() {
			actions.ClearAssetFilters()
		})
	}
	if actions.AssetFolder == nil {
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(actions.TagFilterCatalog.noticeForSnapshot(actions.AssetStatus)).Style(s.FontSize(11), s.TextColor(theme.TextMuted))
	}
	if actions.SetAssetSort != nil {
		value := actions.AssetSort.label()
		selected := ui.NewSignal(value)
		ui.Select(selected, []string{"Newest first", "Oldest first", "Name A to Z", "Name Z to A"}).
			Label("Asset sort").HasPopup(ui.PopupListBox).OnChange(func() {
			if order, ok := parseAssetSortOrder(selected.Get()); ok {
				actions.SetAssetSort(order)
			}
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if actions.AssetFolder == nil && actions.UndatedAssetCount && actions.AssetSort <= assetsOldestFirst {
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Some timestamps are not canonical UTC values; those assets remain after dated assets in loaded order.").
			Style(s.FontSize(11), s.TextColor(theme.TextMuted))
	}
}

func renderAssetBrowseStatus(actions workspaceActions, theme *ui.Theme, assetCount, visibleCount int) {
	if actions.AssetFolder == nil {
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf("%d shown of %d %s", visibleCount, assetCount, actions.AssetStatus.labelLower()).
			Style(s.FontSize(11), s.TextColor(theme.TextMuted))
	}
	renderAssetEmptyStatus(actions, theme, assetCount, visibleCount)
}

func renderAssetEmptyStatus(actions workspaceActions, theme *ui.Theme, assetCount, visibleCount int) {
	if actions.AssetFolder != nil {
		if !actions.AssetFolder.pending && !actions.AssetFolder.failed && assetCount == 0 {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("No image assets in this folder.").Style(s.TextColor(theme.TextMuted))
		}
	} else if visibleCount == 0 && assetCount == 0 {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if actions.AssetStatus == assetStatusTrashed {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("Trash is empty.").Style(s.Padding(12), s.TextColor(theme.TextMuted))
		} else if actions.AssetStatus == assetStatusArchived {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("No archived assets in this repository.").Style(s.Padding(12), s.TextColor(theme.TextMuted))
		} else {
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("No image assets in this repository.").Style(s.Padding(12), s.TextColor(theme.TextMuted))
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
		// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(message).Style(s.Padding(12), s.TextColor(theme.TextMuted))
	}
}
