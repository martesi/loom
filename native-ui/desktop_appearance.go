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

func applyDesktopAppearance(c *ui.Context, values repoconfig.Appearance) {
	if values.Theme == "system" && values.Density != "compact" {
		c.SetThemes(nil, nil)
		return
	}
	light := ui.LightTheme().WithPreferences(c.Preferences())
	dark := ui.DarkTheme().WithPreferences(c.Preferences())
	if values.Density == "compact" {
		light.Spacing, dark.Spacing = 3, 3
	}
	switch values.Theme {
	case "light":
		c.SetTheme(light)
	case "dark":
		c.SetTheme(dark)
	default:
		c.SetThemes(light, dark)
	}
}

func (d *Desktop) syncAppearanceSettingsOnUI() {
	appearance := d.appearanceState()
	d.settingsSnapshot.Theme = appearance.values.Theme
	state := d.settingsSnapshot.Availability[SettingTheme]
	state.LoadFailed = appearance.loadErr
	state.Saving = appearance.saving
	state.SaveFailed = appearance.failed == SettingTheme
	d.settingsSnapshot.Availability[SettingTheme] = state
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
				if !d.closed {
					if err != nil {
						d.showWorkspaceActionFailureOnUI("Couldn’t save appearance", "The previous appearance is still active. Choose a value to retry.")
					} else {
						d.clearWorkspaceActionFailureOnUI("Couldn’t save appearance")
					}
					if d.settingsOpen {
						d.syncAppearanceSettingsOnUI()
					}
				}
				if !d.closed || appearance.invalidateWindows != nil {
					d.deferUIEffect(invalidate)
				}
			})
		})
	}()
}
