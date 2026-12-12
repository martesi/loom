package nativeui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *Desktop) renderCanvasAssetControls(actions workspaceActions, current func() workspaceActions, theme *ui.Theme) {
	panel := ui.Column().Key("canvas-asset-controls").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	filtersOpen := ui.NewSignal(false)
	panel.Children(func() {
		ui.Dynamic(func() {
			if actions.ReadAssetBrowse != nil {
				actions.ReadAssetBrowse()
			}
			actions := current()

			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Style(s.Padding(17, 8, 4)).Children(func() {
				renderAssetSavedViewFields(actions.AssetViews, theme, true)
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center)).Children(func() {
					renderCanvasAssetLayoutChoice(actions)
					renderCanvasGallerySize(actions, theme)
					if actions.SetAssetSort == nil {
						return
					}
					order := actions.AssetSort.label()
					// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep order in a *ui.Signal and pass it
					// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					chosen := ui.NewSignal(order)
					ui.Select(chosen, []string{"Newest first", "Oldest first", "Name A to Z", "Name Z to A"}).
						Label("Asset sort").HasPopup(ui.PopupListBox).Style(s.MarginStart(s.AutoMargin), s.Width(98), s.MinWidth(0), s.Height(28), s.Padding(0, 8), s.Gap(4), s.Radius(4), s.FontSize(11), s.Background(theme.Background)).OnChange(func() {
						if sort, ok := parseAssetSortOrder(chosen.Get()); ok {
							actions.SetAssetSort(sort)
						}
					})
				})
				renderCanvasGalleryCaptions(actions, theme)
			})
		})
		// TODO(mygo 1.0): .Background(theme.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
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
			// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			renderAssetSearch(actions).Placeholder("Search assets").Style(s.Height(32), s.Padding(0, 8), s.Radius(4), s.FontSize(12), s.Background(theme.Background))
			label := func() string {
				if count := chips(); count > 0 {
					return fmt.Sprintf("Filters %d", count)
				}
				return "Filters"
			}
			// TODO(mygo 1.0): this handler changes *filtersOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Button(label).Label("Filters").Expanded(filtersOpen).
				Style(s.MinWidth(58), s.Height(32), s.Padding(0, 10), s.Radius(4), s.FontSize(11), s.FontWeight(600), s.TextColor(theme.TextMuted), s.Background(theme.Background)).OnClick(func() {
				filtersOpen.Set(!filtersOpen.Get())
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.Show(filtersOpen, func() {
			// TODO(mygo 1.0): .Border(theme.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
					ui.Button(text+" ×").Key(label).Label(label).Style(s.FontSize(11), s.MaxWidth(175), s.MinWidth(0)).OnClick(func() {
						remove()
					})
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
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				workspace, generation, version := d.workspace, d.generation, d.assetStatusVersion
				ui.Button("Clear filters").OnClick(func() {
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
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep status in a *ui.Signal and pass it
		chosen := ui.NewSignal(status)
		ui.Select(chosen, []string{"Active", "Archived", "All statuses", "Trash", "Missing"}).
			Label("Asset status").Style(s.Width(s.Fill)).OnChange(func() {
			d.changeDrawerAssetState(actions, chosen.Get())
		})
	}
	if actions.SetPairingFilter != nil {
		pairing := actions.PairingFilter.label()
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep pairing in a *ui.Signal and pass it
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
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep tag in a *ui.Signal and pass it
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
		ui.Select(fit, []string{"Crop", "Fit"}).Label("Gallery image fit").OnChange(func() {
			options.contain = fit.Get() == "Fit"
			save()
		})
		filename := ui.NewSignal(!options.hideFilename)
		ui.Checkbox(filename, "Filename").OnChange(func() { options.hideFilename = !filename.Get(); save() })
		dimensions := ui.NewSignal(!options.hideDimensions)
		ui.Checkbox(dimensions, "Dimensions").OnChange(func() { options.hideDimensions = !dimensions.Get(); save() })
		tags := ui.NewSignal(options.showTags)
		ui.Checkbox(tags, "Tags").OnChange(func() { options.showTags = tags.Get(); save() })
		prompt := ui.NewSignal(options.showPrompt)
		ui.Checkbox(prompt, "Prompt").OnChange(func() { options.showPrompt = prompt.Get(); save() })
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
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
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
