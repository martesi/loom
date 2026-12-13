package nativeui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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
	cacheOpener              ui.Element
	cacheConfirm             *ui.Signal[bool]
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
	ShortcutSaving          func() bool
	OnRescan                func()
	OnInvalidateCache       func()
}

// SettingsView renders the settings dialog's three Wails sections using only
// injected data and actions. The returned view owns only transient tab state.
func SettingsView(data *SettingsSnapshot, actions SettingsActions) func() {
	return SettingsViewWithState(data, actions, &SettingsViewState{})
}

// SettingsViewWithState keeps tab and nested-confirmation state with its host.
// The host can select an initial tab before opening the persistent view.
func SettingsViewWithState(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) func() {
	return settingsViewWithState(data, actions, state, true)
}

func settingsViewWithState(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, showHeading bool) func() {
	return settingsViewWithSnapshot(func() *SettingsSnapshot { return data }, actions, state, showHeading)
}

func settingsViewWithSnapshot(data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, showHeading bool) func() {
	if state == nil {
		state = &SettingsViewState{}
	}
	return func() {
		c := ui.Current()
		theme := c.Theme()
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(canvasShellCard(theme)), s.Padding(0, 16, 16), s.Gap(12)).Children(func() {
			if showHeading {
				ui.Text("Settings").Style(s.FontSize(16), s.FontWeight(600), s.TextColor(s.Palette.Text))
			}
			state.cacheConfirm = ui.NewSignal(state.ConfirmCacheInvalidation)
			settingsSections(data, actions, state)
			ui.Effect(func() {
				open := state.cacheConfirm.Get()
				if state.ConfirmCacheInvalidation && !open && state.cacheOpener.Valid() {
					state.cacheOpener.Focus(ui.FocusOptions{PreventScroll: true})
				}
				state.ConfirmCacheInvalidation = open
			})
			ui.DialogBase(state.cacheConfirm, func(_, panel ui.Element) {
				width := c.Size().Get().Width
				const title = "Invalidate generated renditions?"
				panel.Label(title).Style(s.Width(min(448, max(0, width-32))), s.Padding(20), s.Gap(8), s.Radius(8), s.Background(canvasShellCard(theme)), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Color: s.RGBA(0, 0, 0, .18)})).Children(func() {
					ui.Text(title).Role(ui.RoleHeading).Style(s.FontSize(14), s.FontWeight(650), s.TextColor(s.Palette.Text))
					ui.Text("This deletes generated renditions only. It never deletes source files.").
						Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Justify(s.End), s.Margin(12, 0, 0, 0)).Children(func() {
						cancel := ui.Button("Cancel").Style(s.Height(32), s.Padding(0, 12), s.FontSize(12), s.FontWeight(600))
						cancel.Style(s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))
						cancel.OnClick(func() {
							state.cacheConfirm.Set(false)
						})
						busy := func() bool {
							snapshot := data()
							return snapshot.BusyOperation != "" || !snapshot.RepositoryOpen
						}
						confirm := ui.Button("Invalidate cache").Style(s.Height(32), s.Padding(0, 12), s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.
							Danger), s.BorderWidth(1), s.BorderColor(s.Palette.
							Danger.Alpha(.30))).Disabled(busy)
						confirm.Style(s.Background(s.Transparent), s.Hover(s.Background(s.Palette.Danger.Alpha(.08))))
						confirm.OnClick(func() {
							if !busy() && state.cacheConfirm.Peek() {
								state.cacheConfirm.Set(false)
								if actions.OnInvalidateCache != nil {
									actions.OnInvalidateCache()
								}
							}
						})
					})
				})
			})
		})
	}
}

const settingsSectionInset = 7

func settingsSections(data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	c := ui.Current()
	width := c.Size().Get().Width
	wide := width >= 640
	activeTab := ui.NewSignal(state.ActiveTab)
	var targets [3]ui.Element
	recording := ui.NewSignal(state.recordingShortcut)
	navigate := func(index int) {
		state.ActiveTab = index
		activeTab.Set(index)
		targets[index].ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
		state.cancelShortcutRecording()
		recording.Set("")
	}
	nav := func() {
		var items ui.Element
		if wide {
			items = ui.Column().Style(s.Width(160), s.NoShrink(true), s.Gap(8))
		} else {
			items = ui.Row().Style(s.Width(s.Fill), s.Gap(8))
		}
		items.Style(s.Margin(settingsSectionInset, 0, 0, 0)).Role(ui.RoleNavigation).Label("Settings sections").Children(func() {
			for index, label := range []string{"Appearance", "Keyboard", "Repository"} {
				item := ui.ButtonBase().Label(label).Style(s.MinHeight(32), s.Padding(4, 12), s.Radius(4), s.Justify(s.Start))
				if wide {
					item.Style(s.Width(s.Fill))
				}
				ui.Effect(func() {
					if index == activeTab.Get() {
						item.Current(ui.CurrentPage)
					} else {
						item.Current(ui.CurrentNone)
					}
				})
				item.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
				item.Children(func() { ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true)) })
				item.OnClick(func() { navigate(index) })
			}
		})
	}
	sections := func() {
		scroll := ui.ScrollView().Key("settings-scroll").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.MinHeight(0))
		if wide {
			scroll.Style(s.Height(s.Fill))
		} else {
			scroll.Style(s.Width(s.Fill))
		}
		scroll.Label("Settings content").Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(24-settingsSectionInset)).Children(func() {
				settingsSection(state, settingsTabAppearance, &targets[settingsTabAppearance], func() {
					appearanceSettings(data, actions)
					ui.Show(func() bool { return data().StorageFailed }, func() {
						ui.Text("Changes will not be saved on this device.").Role(ui.RoleStatus).Style(s.TextColor(s.Palette.Danger))
					})
				})
				settingsSection(state, settingsTabKeyboard, &targets[settingsTabKeyboard], func() {
					ui.DynamicOn(func() string {
						if recording.Get() != "" {
							return ""
						}
						return data().ShortcutFeedback
					}, func(message string) {
						if message != "" {
							ui.Text(message).Key("shortcut-status").Role(ui.RoleStatus)
						}
					})
					ui.Watch(func() bool { return !data().RebindingUnavailable }, func(ready, _ bool) {
						if ready && state.pendingShortcut.key != ui.KeyUnknown && actions.OnShortcutSave != nil {
							id, chord := state.recordingShortcut, state.pendingShortcut
							state.cancelShortcutRecording()
							recording.Set("")
							c.Post(func() { actions.OnShortcutSave(id, chord) })
						}
					})
					shortcuts := ui.NewMemoFunc(func() []SettingsShortcut { return data().Shortcuts }, slices.Equal)
					ui.Dynamic(func() { keyboardSettings(shortcuts.Get(), data, actions, state, recording) })
				})
				settingsSection(state, settingsTabRepository, &targets[settingsTabRepository], func() {
					ui.DynamicOn(data, func(snapshot *SettingsSnapshot) { repositorySettings(snapshot, actions, state) })
				})
			})
		})
	}
	if wide {
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(16), s.Align(s.Start)).Children(func() {
			nav()
			sections()
		})
	} else {
		nav()
		sections()
	}
	state.jumpToSection = false
}

func settingsSection(state *SettingsViewState, index int, target *ui.Element, content func()) {
	section := ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(settingsSectionInset, 0, 0, 0)).Ref(target).Children(content)
	if state.jumpToSection && state.ActiveTab == index {
		section.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
	}
}

func appearanceSettings(data func() *SettingsSnapshot, actions SettingsActions) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Appearance").Role(ui.RoleHeading).Style(s.FontSize(14), s.LineHeight(1.43), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Field("Theme", func() {
			value := func() string { return titleCaseSetting(data().Theme, "System") }
			chosen := ui.NewSignal(value())
			ui.Watch(value, func(next, _ string) { chosen.Set(next) })
			settingsSelect(chosen, []string{"System", "Light", "Dark"}).Label("Theme").Style(settingsSelectStyle(40, 4)).Disabled(func() bool { return settingDisabled(data(), SettingTheme) }).OnChange(func() {
				if actions.OnThemeChange != nil {
					actions.OnThemeChange(strings.ToLower(chosen.Get()))
				}
			})
			ui.DynamicOn(func() SettingAvailability { return data().Availability[SettingTheme] }, func(_ SettingAvailability) {
				settingStatus(data(), SettingTheme, "Theme")
			})
		})
		ui.Field("Density", func() {
			value := func() string { return titleCaseSetting(data().Density, "Comfortable") }
			chosen := ui.NewSignal(value())
			ui.Watch(value, func(next, _ string) { chosen.Set(next) })
			settingsSelect(chosen, []string{"Comfortable", "Compact"}).Label("Density").Style(settingsSelectStyle(40, 4)).Disabled(func() bool { return settingDisabled(data(), SettingDensity) }).OnChange(func() {
				if actions.OnDensityChange != nil {
					actions.OnDensityChange(strings.ToLower(chosen.Get()))
				}
			})
			ui.DynamicOn(func() SettingAvailability { return data().Availability[SettingDensity] }, func(_ SettingAvailability) {
				settingStatus(data(), SettingDensity, "Density")
			})
		})
	})
}

func (state *SettingsViewState) cancelShortcutRecording() {
	state.recordingShortcut = ""
	state.pendingShortcut = shortcutChord{}
}

func keyboardSettings(shortcuts []SettingsShortcut, data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, recording *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text("Keyboard").Role(ui.RoleHeading).Style(s.FontSize(14), s.LineHeight(1.43), s.Margin(0, 0, 8, 0), s.FontWeight(600), s.TextColor(s.Palette.Text))
		if len(shortcuts) == 0 {
			ui.Text("No keyboard shortcuts are available.").Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		category := ""
		for _, shortcut := range shortcuts {
			if shortcut.Category != category {
				gap := float32(0)
				if category != "" {
					gap = 12
				}
				category = shortcut.Category
				ui.Text(category).Style(s.Margin(gap, 0, 0, 0), s.FontSize(12), s.FontWeight(650), s.TextColor(s.Palette.TextMuted))
			}
			ui.Row().Key(shortcut.ID).Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(16), s.Align(s.Start)).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(shortcut.Label).Style(s.FontSize(14), s.TextColor(s.Palette.Text))
					if shortcut.Context != "" {
						ui.Text(shortcut.Context).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				})
				if shortcut.Customizable {
					active := func() bool { return recording.Get() == shortcut.ID }
					disabled := func() bool {
						return !shortcut.Rebindable || actions.OnShortcutSave == nil || data().RebindingUnavailable && !active()
					}
					button := ui.ButtonBase().Label(fmt.Sprintf("Change shortcut for %s", shortcut.Label)).
						Tooltip("Change shortcut").Description(func() string {
						if active() {
							return "Press a shortcut. Press Escape to cancel."
						}
						return displayShortcutText(shortcut.Shortcut)
					}).
						Style(s.MinWidth(96), s.Height(32), s.Padding(0, 8), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, .15))).Disabled(disabled)
					button.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
					button.Children(func() {
						ui.Show(active, func() { ui.Text("Press keys…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) })
						ui.Show(func() bool { return !active() }, func() { shortcutKeycapsWithBackground(shortcut.Shortcut, s.RGBA(0, 0, 0, .06)) })
					})
					stop := func() {
						state.cancelShortcutRecording()
						recording.Set("")
					}
					button.OnKey(func(event ui.KeyEvent) bool {
						if !active() || event.Repeat || event.Key == ui.KeyUnknown {
							return false
						}
						if event.Key == ui.KeyEscape {
							stop()
							return true
						}
						chord := shortcutChord{event.Mods, event.Key}
						if data().RebindingUnavailable || actions.ShortcutSaving != nil && actions.ShortcutSaving() {
							state.pendingShortcut = chord
							return true
						}
						stop()
						actions.OnShortcutSave(shortcut.ID, chord)
						return true
					}).OnClick(func() {
						if !disabled() {
							if active() {
								stop()
							} else {
								state.recordingShortcut = shortcut.ID
								recording.Set(shortcut.ID)
								button.Focus()
							}
						}
					})
					if shortcut.Overridden && actions.OnShortcutSave != nil {
						ui.Button("Reset").Label(fmt.Sprintf("Reset shortcut for %s", shortcut.Label)).Disabled(disabled).OnClick(func() {
							stop()
							actions.OnShortcutSave(shortcut.ID, shortcutChord{})
						})
					}
				} else {
					shortcutKeycapsWithBackground(shortcut.Shortcut, s.RGBA(0, 0, 0, .06))
				}
			})
		}
		ui.Text("Scroll to pan, Ctrl/Cmd + scroll to zoom, and Space + drag to pan.").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func repositorySettings(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Repository").Role(ui.RoleHeading).Style(s.FontSize(14), s.LineHeight(1.43), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text("Scan for source changes or remove generated renditions.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if !data.RepositoryOpen {
			ui.Text("Open a repository to use repository settings and actions.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		settingsRepositoryField("Import files as", 3,
			"Applies when importing from the desktop file picker. Clipboard import copies unless it is explicitly marked as cut.", func() {
				value := titleCaseSetting(data.ImportMode, "Copy")
				if data.ImportMode != "move" && data.ImportMode != "link" {
					value = "Copy"
				}
				chosen := ui.NewSignal(value)
				settingsSelect(chosen, []string{"Copy", "Move", "Link"}).
					Label("Import files as").
					Style(settingsSelectStyle(32, 4), s.Padding(0, 8), s.FontSize(14), s.Width(s.Fit), s.MinWidth(0), s.BorderColor(s.Palette.Border)).
					Disabled(settingDisabled(data, SettingImportMode)).
					OnChange(func() {
						if actions.OnImportModeChange != nil {
							actions.OnImportModeChange(strings.ToLower(chosen.Get()))
						}
					})
				settingStatus(data, SettingImportMode, "Import files as")
			})
		settingsRepositoryField("View layout width", 7,
			"Controls how View arranges components. The canvas width is sampled when arranging; resizing does not rearrange the board.", func() {
				value := data.ViewLayoutWidth
				if value == "" {
					value = "Use canvas width"
				}
				options := []string{"Use canvas width", "1200", "1800", "2400"}
				if data.ViewLayoutWidth != "" && !containsString(options, data.ViewLayoutWidth) {
					options = append(options, data.ViewLayoutWidth)
				}
				chosen := ui.NewSignal(value)
				settingsSelect(chosen, options).Label("View layout width").Style(settingsSelectStyle(32, 16)).Disabled(settingDisabled(data, SettingViewLayoutWidth)).OnChange(func() {
					if actions.OnViewLayoutWidthChange != nil {
						if chosen.Get() == "Use canvas width" {
							actions.OnViewLayoutWidthChange("")
						} else {
							actions.OnViewLayoutWidthChange(chosen.Get())
						}
					}
				})
				settingStatus(data, SettingViewLayoutWidth, "View layout width")
			})
		settingsRepositoryField("Group spacing", 0,
			"Space between groups in canvas units. Applies the next time you auto-arrange View or the whole canvas in Edit.", func() {
				value := normalizeGroupSpacing(data.GroupSpacing)
				if value == "120" {
					value = "120 (default)"
				}
				chosen := ui.NewSignal(value)
				settingsSelect(chosen, []string{"60", "120 (default)", "180", "240"}).Label("Group spacing").Style(settingsSelectStyle(32, 16)).Disabled(settingDisabled(data, SettingGroupSpacing)).OnChange(func() {
					raw := chosen.Get()
					if actions.OnGroupSpacingChange != nil {
						if raw == "120 (default)" {
							raw = ""
						}
						actions.OnGroupSpacingChange(raw)
					}
				})
				settingStatus(data, SettingGroupSpacing, "Group spacing")
			})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			rescan := ui.Button("Rescan repository").Style(s.Height(32), s.Padding(0, 12), s.FontSize(12), s.FontWeight(600), s.Radius(4), s.Background(s.Transparent), s.BorderColor(s.RGBA(0, 0, 0, .16))).
				Disabled(data.BusyOperation != "" || actions.OnRescan == nil)
			if data.BusyOperation == "rescan" {
				rescan.Label("Rescanning…")
			}
			rescan.OnClick(func() {
				if actions.OnRescan != nil {
					actions.OnRescan()
				}
			})
			invalidate := ui.Button("Invalidate cache").Style(s.Height(32), s.Padding(0, 12), s.FontSize(12), s.FontWeight(600), s.Radius(4), s.Background(s.Transparent), s.TextColor(s.Palette.Danger),
				s.BorderColor(s.Palette.Danger.Alpha(.30)), s.Hover(s.Background(s.Palette.Danger.Alpha(.08)))).
				Ref(&state.cacheOpener).Disabled(data.BusyOperation != "" || actions.OnInvalidateCache == nil)
			invalidate.OnClick(func() {
				if actions.OnInvalidateCache != nil {
					state.cacheConfirm.Set(true)
				}
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(16)).Children(func() {
			if data.BusyOperation == "rescan" {
				settingsRepositoryStatus("Rescanning repository…")
			} else if data.BusyOperation == "invalidate" {
				settingsRepositoryStatus("Removing generated renditions…")
			}
			if data.Feedback != "" {
				settingsRepositoryStatus(data.Feedback)
			}
		})
	})
}

func settingsRepositoryField(label string, after float32, help string, control func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Margin(0, 0, after, 0)).Children(func() {
		ui.Field(label, control).Style(s.Gap(4))
		ui.Text(help).Style(s.FontSize(12), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted))
	})
}

func settingsSelect(selected *ui.Signal[string], options []string) ui.Element {
	theme := ui.Current().Theme()
	selectParts := ui.SelectBase(selected)
	trigger := selectParts.Trigger.Value(selected).Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6),
		s.BorderWidth(1), s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	trigger.Children(func() {
		ui.Text(selected).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			p.Icon(chevronDownIcon, bounds, theme.TextMuted)
		})
	})
	selectParts.Popup(func(panel ui.Element) {
		panel.Style(s.Width(s.Fit), s.MinWidth(0), s.MaxHeight(384), s.Padding(4, 0), s.Radius(6),
			s.Background(canvasShellCard(theme)), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, .10)),
			s.Overflow(s.Scroll), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .16)}))
		for _, option := range options {
			selectParts.Item(option).Label(option).Style(
				s.Width(s.Fill), s.Height(30.75), s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(0, 10),
				s.Gap(8), s.Radius(4), s.FontSize(12.5), s.Focused(s.Background(paletteActiveBackground(theme))),
			).Children(func() {
				ui.Box().Style(s.Width(14), s.NoShrink(true)).AccessHidden(true).Children(func() {
					ui.Show(func() bool { return selected.Get() == option }, func() {
						ui.Text("✓").Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
					})
				})
				ui.Text(option).Style(s.SingleLine(true))
			})
		}
	}, ui.Placement{Align: s.Start, Offset: 4, EdgeMargin: 16})
	return trigger
}

func settingsSelectStyle(height, radius float32) s.Attr {
	return s.Of(s.Height(height), s.Padding(0, 8), s.Radius(radius), s.FontSize(12),
		s.FontWeight(500), s.Background(canvasShellCard(ui.Current().Theme())), s.BorderColor(s.RGBA(0, 0, 0, .15)))
}

func settingsRepositoryStatus(message string) {
	ui.Text(message).Role(ui.RoleStatus).Style(s.FontSize(12), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted))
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

func settingStatus(data *SettingsSnapshot, key SettingKey, label string) {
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
		ui.Text(message).Role(ui.RoleStatus).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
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
