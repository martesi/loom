package nativeui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *Desktop) renderCanvasAssetControls(actions workspaceActions, current func() workspaceActions, theme *ui.Theme) {
	panel := ui.Column().Key("canvas-asset-controls").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4))
	filtersOpen := ui.NewSignal(false)
	panel.Children(func() {
		ui.Dynamic(func() {
			if actions.ReadAssetBrowse != nil {
				actions.ReadAssetBrowse()
			}
			actions := current()

			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Style(s.Padding(17, 8, 4)).Children(func() {
				renderAssetSavedViewFields(actions.AssetViews, theme, true)
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center)).Children(func() {
					renderCanvasAssetLayoutChoice(actions)
					renderCanvasGallerySize(actions, theme)
					if actions.SetAssetSort == nil {
						return
					}
					order := actions.AssetSort.label()
					chosen := ui.NewSignal(order)
					ui.Select(chosen, []string{"Newest first", "Oldest first", "Name A to Z", "Name Z to A"}).
						Label("Asset sort").HasPopup(ui.PopupListBox).Style(s.MarginStart(s.AutoMargin), s.Width(108), s.MinWidth(0), s.Height(28), s.Padding(0, 8), s.Gap(4), s.Radius(4), s.FontSize(11), s.Background(theme.Background)).OnChange(func() {
						if sort, ok := parseAssetSortOrder(chosen.Get()); ok {
							actions.SetAssetSort(sort)
						}
					})
				})
				renderCanvasGalleryCaptions(actions, theme)
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(theme.Border)).Style(s.Margin(0, 0, 4))
		chips := func() int {
			if actions.ReadAssetBrowse != nil {
				actions.ReadAssetBrowse()
			}
			actions := current()
			count := 0
			for _, active := range []bool{actions.AssetSearch != "", actions.AssetStatus != assetStatusActive ||
				actions.AvailabilityFilter != availabilityAllActive, actions.PairingFilter != pairingAll, actions.TagFilterKey != 0} {
				if active {
					count++
				}
			}
			return count
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			renderAssetSearch(actions).Placeholder("Search assets").Style(s.Height(32), s.Padding(0, 8), s.Radius(4), s.FontSize(12), s.Background(theme.Background))
			label := func() string {
				if count := chips(); count > 0 {
					return fmt.Sprintf("Filters %d", count)
				}
				return "Filters"
			}
			ui.Button(label).Label("Filters").Expanded(filtersOpen).
				Style(s.MinWidth(58), s.Height(32), s.Padding(0, 10), s.Radius(4), s.FontSize(11), s.FontWeight(600), s.TextColor(theme.TextMuted), s.Background(theme.Background)).OnClick(func() {
				filtersOpen.Set(!filtersOpen.Get())
			})
		})
		ui.Show(filtersOpen, func() {
			panel := ui.Column().Key("drawer-filters").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4), s.Padding(6), s.BorderWidth(1), s.BorderColor(theme.Border), s.Radius(4))
			panel.Children(func() {
				ui.Dynamic(func() {
					if actions.ReadAssetBrowse != nil {
						actions.ReadAssetBrowse()
					}
					d.renderCanvasAssetFilters(current())
				})
			})
		})
		ui.Dynamic(func() {
			if chips() == 0 {
				return
			}
			actions := current()
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Role(ui.RoleGroup).Label("Active asset filters").Children(func() {
				chip := func(text, label string, remove func()) {
					ui.ButtonBase().Key(label).Label(label).Style(s.Height(23), s.Padding(0, 8), s.Radius(12),
						s.MaxWidth(175), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center), s.Background(canvasPrimarySoft(theme))).
						Children(func() {
							ui.Row().Style(s.MinWidth(0), s.Gap(4), s.Align(s.Center)).Children(func() {
								ui.Text(text).Style(s.FontSize(11), s.FontWeight(600), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
								ui.Text("×").Style(s.FontSize(11), s.FontWeight(600), s.NoShrink(true))
							})
						}).OnClick(remove)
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
				workspace, generation, version := d.workspace, d.generation, d.assetStatusVersion
				ui.ButtonBase().Label("Clear filters").Style(s.Height(23), s.Padding(0, 8), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
					s.Hover(s.Background(theme.Background))).Children(func() {
					ui.Text("Clear filters").Style(s.FontSize(11), s.FontWeight(600), s.Underline(true), s.TextColor(theme.TextMuted))
				}).OnClick(func() {
					d.runOnUI(func() {
						if d.workspace != workspace || d.generation != generation || d.assetStatusVersion != version || !d.canvasDrawersAvailableOnUI() {
							return
						}
						d.setAssetStatusOnUI(assetStatusActive)
						if clear := d.clearAssetFiltersActionOnUI(); clear != nil {
							clear()
						}
					})
				})
			})
		})
	})
}

func drawerAssetStatusLabel(actions workspaceActions) string {
	if actions.AvailabilityFilter != availabilityAllActive {
		return "Missing"
	}
	return actions.AssetStatus.label()
}

func (d *Desktop) changeDrawerAssetState(actions workspaceActions, label string) {
	d.runOnUI(func() {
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
			d.setAssetStatusOnUI(status)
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
			if action := d.availabilityFilterActionOnUI(); action != nil {
				action(availability)
			}
		}
	})
}

func (d *Desktop) renderCanvasAssetFilters(actions workspaceActions) {
	if actions.SetAssetStatus != nil {
		status := drawerAssetStatusLabel(actions)
		chosen := ui.NewSignal(status)
		ui.Select(chosen, []string{"Active", "Archived", "All statuses", "Trash", "Missing"}).
			Label("Asset status").Style(s.Width(s.Fill)).OnChange(func() {
			d.changeDrawerAssetState(actions, chosen.Get())
		})
	}
	if actions.SetPairingFilter != nil {
		pairing := actions.PairingFilter.label()
		chosen := ui.NewSignal(pairing)
		ui.Select(chosen, []string{"All", "Paired", "Unpaired"}).Label("Asset pairing").Style(s.Width(s.Fill)).OnChange(func() {
			if filter, ok := parseAssetPairingFilter(chosen.Get()); ok {
				actions.SetPairingFilter(filter)
			}
		})
	}
	if actions.SetTagFilter != nil {
		tag := actions.TagFilterCatalog.labelForKey(actions.TagFilterKey)
		labels := actions.TagFilterCatalog.labels
		if actions.TagFilterKey == savedAssetTagKey {
			labels = append(slices.Clone(labels), tag)
		}
		chosen := ui.NewSignal(tag)
		ui.Select(chosen, labels).Label("Asset tags").Style(s.Width(s.Fill)).OnChange(func() {
			if key, ok := actions.TagFilterCatalog.keyForLabel(chosen.Get()); ok {
				actions.SetTagFilter(key)
			}
		})
	}
}

func renderCanvasGallerySize(actions workspaceActions, theme *ui.Theme) {
	if !actions.AssetGallery || actions.SetGalleryOptions == nil {
		return
	}
	options := actions.GalleryOptions
	size := ui.NewSignal(options.size)
	step := func(delta int) {
		next := max(-1, min(1, size.Get()+delta))
		size.Set(next)
		options.size = next
		actions.SetGalleryOptions(options)
	}
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Button("−").Label("Smaller gallery cards").Disabled(func() bool { return size.Get() <= -1 }).OnClick(func() { step(-1) })
		ui.Text(func() string { return fmt.Sprintf("Size %d", size.Get()+2) }).
			Style(s.FontSize(10), s.TextColor(theme.TextMuted))
		ui.Button("+").Label("Larger gallery cards").Disabled(func() bool { return size.Get() >= 1 }).OnClick(func() { step(1) })
	})
}

func renderCanvasGalleryCaptions(actions workspaceActions, theme *ui.Theme) {
	if !actions.AssetGallery || actions.SetGalleryOptions == nil {
		return
	}
	options := actions.GalleryOptions
	save := func() { actions.SetGalleryOptions(options) }
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5), s.Align(s.Center)).Children(func() {
		ui.Text("Image fit").Style(s.FontSize(11), s.TextColor(theme.TextMuted))
		label := "Crop"
		if options.contain {
			label = "Fit"
		}
		fit := ui.NewSignal(label)
		ui.Select(fit, []string{"Crop", "Fit"}).Label("Gallery image fit").Style(s.Width(64), s.MinWidth(0), s.Height(28), s.Padding(0, 8), s.Gap(4), s.Radius(4), s.FontSize(11)).OnChange(func() {
			options.contain = fit.Get() == "Fit"
			save()
		})
		filename := ui.NewSignal(!options.hideFilename)
		ui.Checkbox(filename, "Filename").OnChange(func() { options.hideFilename = !filename.Get(); save() })
		dimensions := ui.NewSignal(!options.hideDimensions)
		ui.Checkbox(dimensions, "Dimensions").OnChange(func() { options.hideDimensions = !dimensions.Get(); save() })
		tags := ui.NewSignal(options.showTags)
		ui.Checkbox(tags, "Tags").OnChange(func() { options.showTags = tags.Get(); save() })
		if extendedWorkspace {
			prompt := ui.NewSignal(options.showPrompt)
			ui.Checkbox(prompt, "Prompt").OnChange(func() { options.showPrompt = prompt.Get(); save() })
		}

	})
}

func renderCanvasAssetLayoutChoice(actions workspaceActions) {
	ui.Row().Role(ui.RoleGroup).Label("Asset view").Style(s.Gap(4)).Children(func() {
		for _, option := range []struct {
			label, symbol string
			gallery       bool
		}{
			{"Asset gallery view", "▦", true},
			{"Asset list view", "☷", false},
		} {
			active := actions.AssetGallery == option.gallery
			button := ui.ButtonBase().Key(option.gallery).Label(option.label).Tooltip(option.label).
				Checked(active).Style(s.Width(28), s.Height(28), s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center))
			if active {
				button.Style(s.Background(s.Palette.Selection))
			} else {
				button.Style(s.Hover(s.Background(s.Palette.Selection)))
			}
			button.Children(func() { ui.Text(option.symbol).Style(s.FontSize(12)) })
			button.OnClick(func() {
				actions.SetAssetGallery(option.gallery)
			})
		}
	})
}
