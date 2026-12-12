package nativeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// SettingsSnapshot is presentation data supplied by the caller. SettingsView
// never reads or writes storage; every change is returned through Actions.
type SettingsSnapshot struct {
	Theme                string
	Density              string
	ImportMode           string
	ViewLayoutWidth      string
	GroupSpacing         string
	RepositoryOpen       bool
	BusyOperation        string
	Feedback             string
	Shortcuts            []SettingsShortcut
	Availability         map[SettingKey]SettingAvailability
	StorageFailed        bool
	RebindingUnavailable bool
	ShortcutFeedback     string
}

type SettingKey string

const (
	SettingTheme           SettingKey = "theme"
	SettingDensity         SettingKey = "density"
	SettingImportMode      SettingKey = "import_mode"
	SettingViewLayoutWidth SettingKey = "view_layout_width"
	SettingGroupSpacing    SettingKey = "group_spacing"
)

// SettingAvailability describes one setting's load/save state. In-flight and
// failed operations disable the control so input cannot act on stale values.
type SettingAvailability struct {
	Loading     bool
	Saving      bool
	LoadFailed  bool
	SaveFailed  bool
	Unavailable bool
}

type SettingsViewState struct {
	ActiveTab                int
	jumpToSection            bool
	ConfirmCacheInvalidation bool
	cacheOpener              ui.Handle
	restoreCacheOpener       bool
	recordingShortcut        string
	pendingShortcut          shortcutChord
}

type SettingsShortcut struct {
	ID           string
	Label        string
	Context      string
	Category     string
	Shortcut     string
	Customizable bool
	Rebindable   bool
	Overridden   bool
}

type SettingsActions struct {
	OnThemeChange           func(string)
	OnDensityChange         func(string)
	OnImportModeChange      func(string)
	OnViewLayoutWidthChange func(string)
	OnGroupSpacingChange    func(string)
	OnShortcutSave          func(string, shortcutChord)
	OnRescan                func()
	OnInvalidateCache       func()
}

// SettingsView renders the settings dialog's three Wails sections using only
// injected data and actions. The returned view owns only transient tab state.
func SettingsView(data *SettingsSnapshot, actions SettingsActions) func(*ui.Context) {
	return SettingsViewWithState(data, actions, &SettingsViewState{})
}

// SettingsViewWithState keeps tab and nested-confirmation state with its host.
// The host can select an initial tab before opening the persistent view.
func SettingsViewWithState(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) func(*ui.Context) {
	return settingsViewWithState(data, actions, state, true)
}

func settingsViewWithState(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, showHeading bool) func(*ui.Context) {
	if state == nil {
		state = &SettingsViewState{}
	}
	return func(c *ui.Context) {
		theme := c.Theme()
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Background(theme.Surface).Padding(16).Gap(12).Children(func() {
			if showHeading {
				ui.Text(c, "Settings").FontSize(16).FontWeight(600).TextColor(theme.Text)
			}
			settingsSections(c, data, actions, state)
			if state.restoreCacheOpener {
				state.restoreCacheOpener = false
				// The closing frame still contains the nested dialog. Restore
				// focus only now, with the opener resolved in the new frame.
				if opener := c.Resolve(state.cacheOpener); !state.ConfirmCacheInvalidation && opener.Valid() && !opener.IsDisabled() {
					opener.Focus(ui.FocusOptions{PreventScroll: true})
				}
			}
			wasOpen := state.ConfirmCacheInvalidation
			ui.DialogBase(c, &state.ConfirmCacheInvalidation, func(_, panel ui.Element) {
				width, _ := c.Size()
				const title = "Invalidate generated renditions?"
				panel.Label(title).Width(min(448, max(0, width-32))).Padding(20).Gap(8).Radius(8).
					Background(canvasShellCard(theme)).Border(1, theme.Border).
					Shadow(0, 10, 24, 0, ui.RGBA(0, 0, 0, .18)).Children(func() {
					ui.Text(c, title).Role(ui.RoleHeading).FontSize(14).FontWeight(650).TextColor(theme.Text)
					ui.Text(c, "This deletes generated renditions only. It never deletes source files.").
						FontSize(13).LineHeight(1.5).TextColor(theme.TextMuted).Wrap()
					ui.Row(c).FillWidth().Wrap().Gap(8).Justify(ui.End).Margin(12, 0, 0, 0).Children(func() {
						cancel := ui.Button(c, "Cancel").Height(32).Padding(0, 12).FontSize(12).FontWeight(600)
						if !cancel.Hovered() {
							cancel.Background(ui.Transparent)
						}
						if cancel.Clicked() {
							state.ConfirmCacheInvalidation = false
						}
						busy := data.BusyOperation != "" || !data.RepositoryOpen
						confirm := ui.Button(c, "Invalidate cache").Height(32).Padding(0, 12).FontSize(12).FontWeight(600).
							TextColor(theme.Danger).Border(1, theme.Danger.Alpha(.30)).Disabled(busy)
						if confirm.Hovered() && !busy {
							confirm.Background(theme.Danger.Alpha(.08))
						} else {
							confirm.Background(ui.Transparent)
						}
						if state.ConfirmCacheInvalidation && confirm.Clicked() && !busy {
							state.ConfirmCacheInvalidation = false
							if actions.OnInvalidateCache != nil {
								actions.OnInvalidateCache()
							}
						}
					})
				})
			})
			state.restoreCacheOpener = wasOpen && !state.ConfirmCacheInvalidation
		})
	}
}

func settingsSections(c *ui.Context, data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	theme := c.Theme()
	width, _ := c.Size()
	wide := width >= 640
	nav := func() {
		var items ui.Element
		if wide {
			items = ui.Column(c).Width(160).Shrink(0).Gap(8)
		} else {
			items = ui.Row(c).FillWidth().Gap(8)
		}
		items.Role(ui.RoleNavigation).Label("Settings sections").Children(func() {
			for index, label := range []string{"Appearance", "Keyboard", "Repository"} {
				item := ui.ButtonBase(c).Label(label).MinHeight(32).Padding(4, 12).Radius(4).Justify(ui.Start)
				if wide {
					item.FillWidth()
				}
				if index == state.ActiveTab {
					item.Current(ui.CurrentPage)
				}
				if item.Hovered() {
					item.Background(theme.SurfaceHover)
				}
				item.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(600).SingleLine() })
				if item.Clicked() {
					state.ActiveTab, state.jumpToSection = index, true
					state.cancelShortcutRecording()
				}
			}
		})
	}
	sections := func() {
		scroll := ui.Scroll(c.Key("settings-scroll")).Grow(1).Shrink(1).MinWidth(0).MinHeight(0)
		if wide {
			scroll.FillHeight()
		} else {
			scroll.FillWidth()
		}
		scroll.Label("Settings content").Children(func() {
			ui.Column(c).FillWidth().Gap(20).Children(func() {
				settingsSection(c.Key("settings-appearance"), state, settingsTabAppearance, func() {
					appearanceSettings(c, data, actions)
					if data.StorageFailed {
						ui.Text(c, "Changes will not be saved on this device.").Role(ui.RoleStatus).TextColor(theme.Danger).Wrap()
					}
				})
				settingsSection(c.Key("settings-keyboard"), state, settingsTabKeyboard, func() {
					if state.recordingShortcut != "" {
						ui.Text(c.Key("shortcut-status"), "Press a shortcut. Press Escape to cancel.").Role(ui.RoleStatus).Wrap()
					} else if data.ShortcutFeedback != "" {
						ui.Text(c.Key("shortcut-status"), data.ShortcutFeedback).Role(ui.RoleStatus).Wrap()
					}
					keyboardSettings(c, data, actions, state)
				})
				settingsSection(c.Key("settings-repository"), state, settingsTabRepository, func() {
					repositorySettings(c, data, actions, state)
				})
			})
		})
	}
	if wide {
		ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Start).Children(func() {
			nav()
			sections()
		})
	} else {
		nav()
		sections()
	}
	state.jumpToSection = false
}

func settingsSection(c *ui.Context, state *SettingsViewState, index int, content func()) {
	section := ui.Column(c).FillWidth().Gap(10).Children(content)
	if state.jumpToSection && state.ActiveTab == index {
		section.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
	}
}

func appearanceSettings(c *ui.Context, data *SettingsSnapshot, actions SettingsActions) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		ui.Text(c, "Appearance").FontSize(16).FontWeight(600).TextColor(theme.Text)
		ui.Field(c, "Theme", func() {
			value := titleCaseSetting(data.Theme, "System")
			control := ui.Select(c, &value, []string{"System", "Light", "Dark"}).Label("Theme").Disabled(settingDisabled(data, SettingTheme))
			if control.Changed() && actions.OnThemeChange != nil {
				actions.OnThemeChange(strings.ToLower(value))
			}
			settingStatus(c, data, SettingTheme, "Theme")
		})
		ui.Field(c, "Density", func() {
			value := titleCaseSetting(data.Density, "Comfortable")
			control := ui.Select(c, &value, []string{"Comfortable", "Compact"}).Label("Density").Disabled(settingDisabled(data, SettingDensity))
			if control.Changed() && actions.OnDensityChange != nil {
				actions.OnDensityChange(strings.ToLower(value))
			}
			settingStatus(c, data, SettingDensity, "Density")
		})
	})
}

func (state *SettingsViewState) cancelShortcutRecording() {
	state.recordingShortcut = ""
	state.pendingShortcut = shortcutChord{}
}

func keyboardSettings(c *ui.Context, data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	if !data.RebindingUnavailable && state.pendingShortcut.key != ui.KeyUnknown && actions.OnShortcutSave != nil {
		id, chord := state.recordingShortcut, state.pendingShortcut
		state.cancelShortcutRecording()
		actions.OnShortcutSave(id, chord)
	}
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Text(c, "Keyboard").FontSize(16).FontWeight(600).TextColor(theme.Text)
		if len(data.Shortcuts) == 0 {
			ui.Text(c, "No keyboard shortcuts are available.").TextColor(theme.TextMuted)
			return
		}
		category := ""
		for _, shortcut := range data.Shortcuts {
			if shortcut.Category != category {
				category = shortcut.Category
				ui.Text(c, category).FontSize(12).FontWeight(650).TextColor(theme.TextMuted)
			}
			ui.Row(c.Key(shortcut.ID)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, shortcut.Label).TextColor(theme.Text)
					if shortcut.Context != "" {
						ui.Text(c, shortcut.Context).FontSize(11).TextColor(theme.TextMuted)
					}
				})
				if shortcut.Customizable {
					disabled := data.RebindingUnavailable || !shortcut.Rebindable || actions.OnShortcutSave == nil
					button := ui.ButtonBase(c).Label(fmt.Sprintf("Change shortcut for %s", shortcut.Label)).
						Tooltip("Change shortcut").Description(displayShortcutText(shortcut.Shortcut)).
						MinWidth(96).Height(32).Padding(0, 8).Radius(4).Center().
						Border(1, theme.Border).Disabled(disabled)
					if button.Hovered() && !disabled {
						button.Background(theme.SurfaceHover)
					}
					button.Children(func() {
						if state.recordingShortcut == shortcut.ID {
							ui.Text(c, "Press keys…").FontSize(12).TextColor(theme.TextMuted)
						} else {
							shortcutKeycaps(c, shortcut.Shortcut)
						}
					})
					if state.recordingShortcut == shortcut.ID {
						button.Focus().OnShortcut(0, ui.KeyEscape, state.cancelShortcutRecording)
						button.HandleInput(func(event ui.InputEvent) bool {
							if event.Kind != ui.InputKeyDown {
								return false
							}
							if !event.Repeat && event.Key != ui.KeyUnknown {
								if event.Key == ui.KeyEscape {
									state.cancelShortcutRecording()
								} else {
									state.pendingShortcut = shortcutChord{event.Mods, event.Key}
								}
							}
							return true
						})
					}
					if button.Clicked() && !disabled {
						if state.recordingShortcut == shortcut.ID {
							state.cancelShortcutRecording()
						} else {
							state.recordingShortcut = shortcut.ID
							button.Focus()
						}
					}
					if shortcut.Overridden && actions.OnShortcutSave != nil {
						if ui.Button(c, "Reset").Label(fmt.Sprintf("Reset shortcut for %s", shortcut.Label)).Disabled(disabled).Clicked() {
							state.cancelShortcutRecording()
							actions.OnShortcutSave(shortcut.ID, shortcutChord{})
						}
					}
				} else {
					shortcutKeycaps(c, shortcut.Shortcut)
				}
			})
		}
		ui.Text(c, "Scroll to pan, Ctrl/Cmd + scroll to zoom, and Space + drag to pan.").FontSize(11).TextColor(theme.TextMuted)
	})
}

func repositorySettings(c *ui.Context, data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Text(c, "Repository").FontSize(16).FontWeight(600).TextColor(theme.Text)
		ui.Text(c, "Scan for source changes or remove generated renditions.").FontSize(12).TextColor(theme.TextMuted)
		if !data.RepositoryOpen {
			ui.Text(c, "Open a repository to use repository settings and actions.").FontSize(12).TextColor(theme.TextMuted)
			return
		}
		ui.Field(c, "Import files as", func() {
			value := titleCaseSetting(data.ImportMode, "Copy")
			if data.ImportMode != "move" && data.ImportMode != "link" {
				value = "Copy"
			}
			control := ui.Select(c, &value, []string{"Copy", "Move", "Link"}).Label("Import files as").AlignSelf(ui.Start).MinWidth(0).Disabled(settingDisabled(data, SettingImportMode))
			if control.Changed() && actions.OnImportModeChange != nil {
				actions.OnImportModeChange(strings.ToLower(value))
			}
			settingStatus(c, data, SettingImportMode, "Import files as")
		})
		ui.Text(c, "Applies when importing from the desktop file picker. Clipboard import copies unless marked as cut.").FontSize(11).TextColor(theme.TextMuted)
		ui.Field(c, "View layout width", func() {
			value := data.ViewLayoutWidth
			if value == "" {
				value = "Use canvas width"
			}
			options := []string{"Use canvas width", "1200", "1800", "2400"}
			if data.ViewLayoutWidth != "" && !containsString(options, data.ViewLayoutWidth) {
				options = append(options, data.ViewLayoutWidth)
			}
			control := ui.Select(c, &value, options).Label("View layout width").Disabled(settingDisabled(data, SettingViewLayoutWidth))
			if control.Changed() && actions.OnViewLayoutWidthChange != nil {
				if value == "Use canvas width" {
					actions.OnViewLayoutWidthChange("")
				} else {
					actions.OnViewLayoutWidthChange(value)
				}
			}
			settingStatus(c, data, SettingViewLayoutWidth, "View layout width")
		})
		ui.Text(c, "Controls how View arranges components. The canvas width is sampled when arranging.").FontSize(11).TextColor(theme.TextMuted)
		ui.Field(c, "Group spacing", func() {
			value := normalizeGroupSpacing(data.GroupSpacing)
			if value == "120" {
				value = "120 (default)"
			}
			control := ui.Select(c, &value, []string{"60", "120 (default)", "180", "240"}).Label("Group spacing").Disabled(settingDisabled(data, SettingGroupSpacing))
			if control.Changed() && actions.OnGroupSpacingChange != nil {
				if value == "120 (default)" {
					value = ""
				}
				actions.OnGroupSpacingChange(value)
			}
			settingStatus(c, data, SettingGroupSpacing, "Group spacing")
		})
		ui.Text(c, "Space between groups in canvas units. Applies the next time you arrange View or the whole canvas in Edit.").FontSize(11).TextColor(theme.TextMuted)
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			rescan := ui.Button(c, "Rescan repository").Height(32).Padding(0, 10).FontSize(12).
				Disabled(data.BusyOperation != "" || actions.OnRescan == nil)
			if data.BusyOperation == "rescan" {
				rescan.Label("Rescanning…")
			}
			if rescan.Clicked() && actions.OnRescan != nil {
				actions.OnRescan()
			}
			invalidate := ui.Button(c, "Invalidate cache").Height(32).Padding(0, 10).FontSize(12).TextColor(theme.Danger).
				Bind(&state.cacheOpener).Disabled(data.BusyOperation != "" || actions.OnInvalidateCache == nil)
			if invalidate.Clicked() && actions.OnInvalidateCache != nil {
				state.ConfirmCacheInvalidation = true
			}
		})
		if data.BusyOperation == "rescan" {
			ui.Text(c, "Rescanning repository…").FontSize(11).TextColor(theme.TextMuted)
		} else if data.BusyOperation == "invalidate" {
			ui.Text(c, "Removing generated renditions…").FontSize(11).TextColor(theme.TextMuted)
		}
		if data.Feedback != "" {
			ui.Text(c, data.Feedback).FontSize(11).TextColor(theme.TextMuted)
		}
	})
}

func settingDisabled(data *SettingsSnapshot, key SettingKey) bool {
	state := data.Availability[key]
	return state.Loading || state.Saving || state.LoadFailed || state.Unavailable
}

func normalizeGroupSpacing(value string) string {
	switch value {
	case "60", "120", "180", "240":
		return value
	default:
		return "120"
	}
}

func settingStatus(c *ui.Context, data *SettingsSnapshot, key SettingKey, label string) {
	state := data.Availability[key]
	message := ""
	switch {
	case state.Loading:
		message = "Loading " + label + "…"
	case state.Saving:
		message = "Saving " + label + "…"
	case state.LoadFailed:
		message = "Could not load the " + label + " setting."
	case state.SaveFailed:
		message = "Could not save the " + label + " setting."
	case state.Unavailable:
		message = label + " is not available in the native preview."
	}
	if message != "" {
		ui.Text(c, message).Role(ui.RoleStatus).FontSize(11).TextColor(c.Theme().Danger)
	}
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func titleCaseSetting(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
