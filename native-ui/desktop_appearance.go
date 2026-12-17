package nativeui

import (
	"context"
	"log"

	"github.com/egoist/mygo/ui"

	"loom/internal/repoconfig"
	"loom/internal/service"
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
	service.SetNativePreviewDiskBudgetBytes(effectivePreviewCacheBytes(values.PreviewCacheBytes))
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
	d.settingsSnapshot.PreviewCacheBytes = appearance.values.PreviewCacheBytes
	for _, key := range []SettingKey{SettingTheme, SettingPreviewCache} {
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
	case SettingPreviewCache:
		bytes, ok := parsePreviewCacheGB(value)
		if !ok {
			return
		}
		next.PreviewCacheBytes = bytes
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
	var repository string
	if d.workspace != nil {
		repository = d.workspace.Repository.Path
	}
	title, detail := "Couldn’t save appearance", "The previous appearance is still active. Choose a value to retry."
	if key == SettingPreviewCache {
		title, detail = "Couldn’t save cache limit", "The previous limit is still active. Enter a value to retry."
	}
	invalidate := appearance.invalidateWindows
	if invalidate == nil {
		invalidate = dispatcher.Invalidate
	}
	d.deferUIEffect(invalidate)

	go func() {
		defer workDone()
		err := next.Save()
		if err != nil {
			log.Printf("loom: save app setting %s: %v", key, err)
		}
		var trimErr error
		if err == nil && key == SettingPreviewCache {
			service.SetNativePreviewDiskBudgetBytes(next.PreviewCacheBytes)
			if repository != "" && next.PreviewCacheBytes < effectivePreviewCacheBytes(previous.PreviewCacheBytes) {
				trimErr = service.PruneNativePreviewDiskCache(context.Background(), repository)
				if trimErr != nil {
					log.Printf("loom: trim preview cache after limit change: %v", trimErr)
				}
			}
		}
		dispatcher.Dispatch(func() {
			d.runOnUI(func() {
				appearance.saving = false
				if err != nil {
					appearance.values, appearance.failed = previous, key
				}
				if !d.closed {
					if err != nil {
						d.showWorkspaceActionFailureOnUI(title, detail)
					} else {
						d.clearWorkspaceActionFailureOnUI(title)
						if trimErr != nil && d.workspace != nil && d.workspace.Repository.Path == repository {
							d.showWorkspaceActionFailureOnUI("Couldn’t trim preview cache", "The limit was saved. Check that the repository’s cache is writable.")
						}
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
