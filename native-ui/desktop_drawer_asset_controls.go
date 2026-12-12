package nativeui

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
)

func (d *Desktop) renderCanvasAssetControls(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	panel := ui.Column(c.Key("canvas-asset-controls")).FillWidth().MinWidth(0).Gap(4)
	filtersOpen := ui.Local(panel, "filters", func() bool { return false })
	panel.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Padding(17, 8, 4).Gap(8).Children(func() {
			renderAssetSavedViewFields(c, actions.AssetViews, theme, true)
			ui.Row(c).FillWidth().Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
				renderCanvasAssetLayoutChoice(c, actions)
				renderCanvasGallerySize(c, actions, theme)
				if actions.SetAssetSort == nil {
					return
				}
				order := actions.AssetSort.label()
				control := ui.Select(c, &order, []string{"Newest first", "Oldest first", "Name A to Z", "Name Z to A"}).
					Label("Asset sort").HasPopup(ui.PopupListBox).MarginStart(ui.Auto).
					Width(108).MinWidth(0).Height(28).Padding(0, 8).Gap(4).Radius(4).FontSize(11).Background(theme.Background)
				if control.Changed() {
					if sort, ok := parseAssetSortOrder(order); ok {
						actions.SetAssetSort(sort)
					}
				}
			})
			renderCanvasGalleryCaptions(c, actions, theme)
		})
		ui.Box(c).FillWidth().Height(1).Margin(0, 0, 4).Background(theme.Border)
		chipCount := 0
		for _, active := range []bool{actions.AssetSearch != "", actions.AssetStatus != assetStatusActive ||
			actions.AvailabilityFilter != availabilityAllActive, actions.PairingFilter != pairingAll, actions.TagFilterKey != 0} {
			if active {
				chipCount++
			}
		}
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			renderAssetSearch(c, actions).Height(32).Padding(0, 8).Radius(4).FontSize(12).
				Background(theme.Background).Placeholder("Search assets")
			label := "Filters"
			if chipCount > 0 {
				label = fmt.Sprintf("Filters %d", chipCount)
			}
			if ui.Button(c, label).Label("Filters").Expanded(*filtersOpen).
				MinWidth(58).Height(32).Padding(0, 10).Radius(4).FontSize(11).FontWeight(600).
				TextColor(theme.TextMuted).Background(theme.Background).Clicked() {
				*filtersOpen = !*filtersOpen
			}
		})
		if *filtersOpen {
			panel := ui.Column(c.Key("drawer-filters")).FillWidth().MinWidth(0).Gap(4).Padding(6).Border(1, theme.Border).Radius(4)
			panel.Children(func() { d.renderCanvasAssetFilters(c, actions) })
		}
		if chipCount > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(4).Role(ui.RoleGroup).Label("Active asset filters").Children(func() {
				chip := func(text, label string, remove func()) {
					badge := ui.ButtonBase(c.Key(label)).Label(label).Height(23).Padding(0, 8).Radius(12).
						MaxWidth(175).MinWidth(0).Center().Background(canvasPrimarySoft(theme))
					badge.Children(func() {
						ui.Row(c).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, text).FontSize(11).FontWeight(600).MinWidth(0).SingleLine().Ellipsis("…")
							ui.Text(c, "×").FontSize(11).FontWeight(600).Shrink(0)
						})
					})
					if badge.Clicked() {
						remove()
					}
				}
				if actions.AssetSearch != "" {
					chip("Search: "+actions.AssetSearch, "Remove search filter: "+actions.AssetSearch, func() { actions.SetAssetSearch("") })
				}
				if actions.AssetStatus != assetStatusActive || actions.AvailabilityFilter != availabilityAllActive {
					status := drawerAssetStatusLabel(actions)
					chip(status, "Remove asset state filter: "+status, func() { d.changeDrawerAssetState(actions, "Active") })
				}
				if actions.PairingFilter != pairingAll {
					pairing := actions.PairingFilter.label()
					chip(pairing, "Remove relationship filter: "+pairing, func() { actions.SetPairingFilter(pairingAll) })
				}
				if actions.TagFilterKey != 0 {
					tag := actions.TagFilterCatalog.displayNameForKey(actions.TagFilterKey)
					chip(tag, "Remove tag filter: "+tag, func() { actions.SetTagFilter(0) })
				}
				clear := ui.ButtonBase(c).Label("Clear filters").Height(23).Padding(0, 8).Radius(12).Center()
				if clear.Hovered() {
					clear.Background(theme.Background)
				}
				clear.Children(func() {
					ui.Text(c, "Clear filters").FontSize(11).FontWeight(600).Underline().TextColor(theme.TextMuted)
				})
				if clear.Clicked() && actions.ClearAssetFilters != nil {
					actions.ClearAssetFilters()
					d.tagFilterKey = 0
					d.changeDrawerAssetState(actions, "Active")
				}
			})
		}
	})
}

func drawerAssetStatusLabel(actions workspaceActions) string {
	if actions.AvailabilityFilter != availabilityAllActive {
		return "Missing"
	}
	return actions.AssetStatus.label()
}

func (d *Desktop) changeDrawerAssetState(actions workspaceActions, label string) {
	if actions.SetAssetStatus == nil || actions.SetAvailabilityFilter == nil {
		return
	}
	status, availability := assetStatusActive, availabilityAllActive
	if label == "Missing" {
		status, availability = assetStatusAll, availabilityMissingActive
	} else {
		var ok bool
		status, ok = parseAssetStatusMode(label)
		if !ok {
			return
		}
	}
	if status != actions.AssetStatus {
		var previousTag string
		var keepTag bool
		if key := d.currentAssetTagKey(); (label == "Missing" || actions.AvailabilityFilter == availabilityMissingActive) && key > 0 && key <= len(actions.TagFilterCatalog.options) {
			previousTag, keepTag = actions.TagFilterCatalog.options[key-1].name, true
		}
		actions.SetAssetStatus(status)
		// The status change invalidates the previous guarded callbacks.
		if action := d.availabilityFilterActionOnUI(); action != nil {
			action(availability)
		}
		if keepTag {
			for _, option := range d.currentAssetTagCatalog().options {
				if option.name == previousTag {
					if setTag := d.tagFilterActionOnUI(); setTag != nil {
						setTag(option.key)
					}
					break
				}
			}
		}
	} else if d.availabilityFilter != availability {
		actions.SetAvailabilityFilter(availability)
	}
}

func (d *Desktop) renderCanvasAssetFilters(c *ui.Context, actions workspaceActions) {
	if actions.SetAssetStatus != nil {
		status := drawerAssetStatusLabel(actions)
		control := ui.Select(c, &status, []string{"Active", "Archived", "All statuses", "Trash", "Missing"}).
			Label("Asset status").FillWidth()
		if control.Changed() {
			d.changeDrawerAssetState(actions, status)
		}
	}
	if actions.SetPairingFilter != nil {
		pairing := actions.PairingFilter.label()
		control := ui.Select(c, &pairing, []string{"All", "Paired", "Unpaired"}).Label("Asset pairing").FillWidth()
		if control.Changed() {
			if filter, ok := parseAssetPairingFilter(pairing); ok {
				actions.SetPairingFilter(filter)
			}
		}
	}
	if actions.SetTagFilter != nil {
		tag := actions.TagFilterCatalog.labelForKey(actions.TagFilterKey)
		labels := actions.TagFilterCatalog.labels
		if actions.TagFilterKey == savedAssetTagKey {
			labels = append(slices.Clone(labels), tag)
		}
		control := ui.Select(c, &tag, labels).Label("Asset tags").FillWidth()
		if control.Changed() {
			if key, ok := actions.TagFilterCatalog.keyForLabel(tag); ok {
				actions.SetTagFilter(key)
			}
		}
	}
}

func renderCanvasGallerySize(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	if !actions.AssetGallery || actions.SetGalleryOptions == nil {
		return
	}
	options := actions.GalleryOptions
	ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, "−").Label("Smaller gallery cards").Disabled(options.size <= -1).Clicked() {
			options.size--
		}
		ui.Textf(c, "Size %d", options.size+2).FontSize(10).TextColor(theme.TextMuted)
		if ui.Button(c, "+").Label("Larger gallery cards").Disabled(options.size >= 1).Clicked() {
			options.size++
		}
	})
	if options != actions.GalleryOptions {
		actions.SetGalleryOptions(options)
	}
}

func renderCanvasGalleryCaptions(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	if !actions.AssetGallery || actions.SetGalleryOptions == nil {
		return
	}
	options := actions.GalleryOptions
	ui.Row(c).FillWidth().Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Image fit").FontSize(11).TextColor(theme.TextMuted)
		fit := "Crop"
		if options.contain {
			fit = "Fit"
		}
		control := ui.Select(c, &fit, []string{"Crop", "Fit"}).Label("Gallery image fit").
			Width(64).MinWidth(0).Height(28).Padding(0, 8).Gap(4).Radius(4).FontSize(11)
		if control.Changed() {
			options.contain = fit == "Fit"
		}
		filename, dimensions := !options.hideFilename, !options.hideDimensions
		ui.Checkbox(c, &filename, "Filename")
		ui.Checkbox(c, &dimensions, "Dimensions")
		ui.Checkbox(c, &options.showTags, "Tags")
		ui.Checkbox(c, &options.showPrompt, "Prompt")
		options.hideFilename, options.hideDimensions = !filename, !dimensions
	})
	if options != actions.GalleryOptions {
		actions.SetGalleryOptions(options)
	}
}

func renderCanvasAssetLayoutChoice(c *ui.Context, actions workspaceActions) {
	ui.Row(c).Role(ui.RoleGroup).Label("Asset view").Gap(4).Children(func() {
		for _, option := range []struct {
			label, symbol string
			gallery       bool
		}{
			{"Asset gallery view", "▦", true},
			{"Asset list view", "☷", false},
		} {
			active := actions.AssetGallery == option.gallery
			button := ui.ButtonBase(c.Key(option.gallery)).Label(option.label).Tooltip(option.label).
				Checked(active).Size(28, 28).Radius(4).Border(1, c.Theme().Border).Center()
			if active || button.Hovered() {
				button.Background(c.Theme().Selection)
			}
			button.Children(func() { ui.Text(c, option.symbol).FontSize(12) })
			if button.Clicked() {
				actions.SetAssetGallery(option.gallery)
			}
		}
	})
}
