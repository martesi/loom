package nativeui

import (
	"log"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
)

type desktopAppearance struct {
	values  repoconfig.Appearance
	loadErr bool
	saving  bool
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

func (d *Desktop) applyAppearanceOnUI(c *ui.Context) {
	theme := c.Theme()
	switch d.appearance.values.Theme {
	case "light":
		if theme.Dark {
			theme = ui.LightTheme().WithPreferences(c.Preferences())
		}
	case "dark":
		if !theme.Dark {
			theme = ui.DarkTheme().WithPreferences(c.Preferences())
		}
	}
	if d.appearance.values.Density == "compact" {
		compact := *theme
		compact.Spacing = 3
		theme = &compact
	}
	c.SetTheme(theme)
}

func (d *Desktop) syncAppearanceSettingsOnUI() {
	d.settingsSnapshot.Theme = d.appearance.values.Theme
	d.settingsSnapshot.Density = d.appearance.values.Density
	for _, key := range []SettingKey{SettingTheme, SettingDensity} {
		state := d.settingsSnapshot.Availability[key]
		state.LoadFailed = d.appearance.loadErr
		state.Saving = d.appearance.saving
		d.settingsSnapshot.Availability[key] = state
	}
}

func (d *Desktop) changeAppearanceOnUI(key SettingKey, value string) {
	if d.closed || !d.settingsOpen || d.appearance.loadErr || d.appearance.saving || d.dispatcher == nil {
		return
	}
	previous := d.appearance.values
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
	d.appearance.values, d.appearance.saving = next, true
	for _, setting := range []SettingKey{SettingTheme, SettingDensity} {
		state := d.settingsSnapshot.Availability[setting]
		state.SaveFailed = false
		d.settingsSnapshot.Availability[setting] = state
	}
	d.syncAppearanceSettingsOnUI()
	dispatcher := d.dispatcher
	d.deferUIEffect(dispatcher.Invalidate)

	go func() {
		defer workDone()
		err := next.Save()
		if err != nil {
			log.Printf("loom: save appearance: %v", err)
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				if d.closed {
					return
				}
				d.appearance.saving = false
				if err != nil {
					d.appearance.values = previous
					state := d.settingsSnapshot.Availability[key]
					state.SaveFailed = true
					d.settingsSnapshot.Availability[key] = state
				}
				if d.settingsOpen {
					d.syncAppearanceSettingsOnUI()
				}
				d.deferUIEffect(dispatcher.Invalidate)
			})
		})
	}()
}
