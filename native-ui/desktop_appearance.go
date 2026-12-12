package nativeui

import (
	"log"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

type desktopAppearance struct {
	values            repoconfig.Appearance
	loadErr           bool
	saving            bool
	failed            SettingKey
	invalidateWindows func()
}

func (d *Desktop) appearanceState() *desktopAppearance {
	if d.sharedAppearance != nil {
		return d.sharedAppearance
	}
	return &d.appearance
}

func loadDesktopAppearance() desktopAppearance {
	values, err := repoconfig.LoadAppearance()
	if err != nil {
		log.Printf("loom: load appearance: %v", err)
	}
	if values.Theme != "light" && values.Theme != "dark" {
		values.Theme = "system"
	}
	if values.Density != "compact" {
		values.Density = "comfortable"
	}
	return desktopAppearance{values: values, loadErr: err != nil}
}

func (d *Desktop) applyAppearanceOnUI() {
	c := ui.Current()
	theme := c.Theme()
	values := d.appearanceState().values
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch values.Theme {
	case "light":
		if theme.Dark {
			theme = ui.LightTheme().WithPreferences(c.Preferences())
		}
	case "dark":
		if !theme.Dark {
			theme = ui.DarkTheme().WithPreferences(c.Preferences())
		}
	}
	if values.Density == "compact" {
		compact := *theme
		compact.Spacing = 3
		theme = &compact
	}
	c.SetTheme(theme)
}

func (d *Desktop) syncAppearanceSettingsOnUI() {
	appearance := d.appearanceState()
	d.settingsSnapshot.Theme = appearance.values.Theme
	d.settingsSnapshot.Density = appearance.values.Density
	for _, key := range []SettingKey{SettingTheme, SettingDensity} {
		state := d.settingsSnapshot.Availability[key]
		state.LoadFailed = appearance.loadErr
		state.Saving = appearance.saving
		state.SaveFailed = appearance.failed == key
		d.settingsSnapshot.Availability[key] = state
	}
}

func (d *Desktop) changeAppearanceOnUI(key SettingKey, value string) {
	appearance := d.appearanceState()
	if d.closed || !d.settingsOpen || appearance.loadErr || appearance.saving || d.dispatcher == nil {
		return
	}
	previous := appearance.values
	next := previous
	switch key {
	case SettingTheme:
		if value != "system" && value != "light" && value != "dark" {
			return
		}
		next.Theme = value
	case SettingDensity:
		if value != "comfortable" && value != "compact" {
			return
		}
		next.Density = value
	default:
		return
	}
	if next == previous {
		return
	}
	workDone := d.trackNoOwnerWork()
	if workDone == nil {
		return
	}
	appearance.values, appearance.saving, appearance.failed = next, true, ""
	d.syncAppearanceSettingsOnUI()
	dispatcher := d.dispatcher
	invalidate := appearance.invalidateWindows
	if invalidate == nil {
		invalidate = dispatcher.Invalidate
	}
	d.deferUIEffect(invalidate)

	go func() {
		defer workDone()
		err := next.Save()
		if err != nil {
			log.Printf("loom: save appearance: %v", err)
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				appearance.saving = false
				if err != nil {
					appearance.values, appearance.failed = previous, key
				}
				if !d.closed && d.settingsOpen {
					d.syncAppearanceSettingsOnUI()
				}
				if !d.closed || appearance.invalidateWindows != nil {
					d.deferUIEffect(invalidate)
				}
			})
		})
	}()
}
