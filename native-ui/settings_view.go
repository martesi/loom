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
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(s.Palette.Surface), s.Padding(16), s.Gap(12)).Children(func() {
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
				// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
				width := c.Size().Get().Width
				const title = "Invalidate generated renditions?"
				// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
				panel.Label(title).Style(s.Width(min(448, max(0, width-32))), s.Padding(20), s.Gap(8), s.Radius(8), s.Background(canvasShellCard(theme)), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Color: s.RGBA(0, 0, 0, .18)})).Children(func() {
					ui.Text(title).Role(ui.RoleHeading).Style(s.FontSize(14), s.FontWeight(650), s.TextColor(s.Palette.Text))
					ui.Text("This deletes generated renditions only. It never deletes source files.").
						Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Justify(s.End), s.Margin(12, 0, 0, 0)).Children(func() {
						cancel := ui.Button("Cancel").Style(s.Height(32), s.Padding(0, 12), s.FontSize(12), s.FontWeight(600))
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						cancel.Style(s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))
						cancel.OnClick(func() {
							state.cacheConfirm.Set(false)
						})
						busy := func() bool {
							snapshot := data()
							return snapshot.BusyOperation != "" || !snapshot.RepositoryOpen
						}
						// TODO(mygo 1.0): .Border(s.Palette.Danger.Alpha(.30)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						confirm := ui.Button("Invalidate cache").Style(s.Height(32), s.Padding(0, 12), s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.
							Danger), s.BorderWidth(1), s.BorderColor(s.Palette.
							Danger.Alpha(.30))).Disabled(busy)
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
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

func settingsSections(data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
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
			items = ui.Column().Style(s.Width(160), s.NoShrink(true), s.Gap(6))
		} else {
			items = ui.Row().Style(s.Width(s.Fill), s.Gap(8))
		}
		items.Role(ui.RoleNavigation).Label("Settings sections").Children(func() {
			for index, label := range []string{"Appearance", "Keyboard", "Repository"} {
				item := ui.ButtonBase().Label(label).Style(s.MinHeight(32), s.Padding(4, 10), s.Radius(4))
				if wide {
					// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
					item.Style(s.Width(s.Fill))
				}
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				ui.Effect(func() {
					if index == activeTab.Get() {
						item.Current(ui.CurrentPage)
					} else {
						item.Current(ui.CurrentNone)
					}
				})
				item.Style(s.Hover(s.Background(s.Palette.SurfaceHover)), s.Background(func() s.Color {
					if index == activeTab.Get() {
						return c.Theme().SurfaceHover
					}
					return s.Transparent
				}))
				item.Children(func() { ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true)) })
				// TODO(mygo 1.0): this handler changes state.ActiveTab, state.jumpToSection, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				item.OnClick(func() { navigate(index) })
			}
		})
	}
	sections := func() {
		scroll := ui.ScrollView().Key("settings-scroll").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.MinHeight(0))
		if wide {
			// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
			scroll.Style(s.Height(s.Fill))
		} else {
			// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
			scroll.Style(s.Width(s.Fill))
		}
		scroll.Label("Settings content").Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
				// TODO(mygo 1.0): settingsSection no longer takes a context: give the key to the element it makes with .Key
				settingsSection(state, settingsTabAppearance, &targets[settingsTabAppearance], func() {
					appearanceSettings(data, actions)
					ui.Show(func() bool { return data().StorageFailed }, func() {
						ui.Text("Changes will not be saved on this device.").Role(ui.RoleStatus).Style(s.TextColor(s.Palette.Danger))
					})
				})
				// TODO(mygo 1.0): settingsSection no longer takes a context: give the key to the element it makes with .Key
				settingsSection(state, settingsTabKeyboard, &targets[settingsTabKeyboard], func() {
					ui.DynamicOn(func() string {
						if recording.Get() != "" {
							return "Press a shortcut. Press Escape to cancel."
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
				// TODO(mygo 1.0): settingsSection no longer takes a context: give the key to the element it makes with .Key
				settingsSection(state, settingsTabRepository, &targets[settingsTabRepository], func() {
					ui.DynamicOn(data, func(snapshot *SettingsSnapshot) { repositorySettings(snapshot, actions, state) })
				})
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
	section := ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Ref(target).Children(content)
	if state.jumpToSection && state.ActiveTab == index {
		section.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
	}
}

func appearanceSettings(data func() *SettingsSnapshot, actions SettingsActions) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Text("Appearance").Style(s.FontSize(16), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Field("Theme", func() {
			value := func() string { return titleCaseSetting(data().Theme, "System") }
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep value in a *ui.Signal and pass it
			chosen := ui.NewSignal(value())
			ui.Watch(value, func(next, _ string) { chosen.Set(next) })
			ui.Select(chosen, []string{"System", "Light", "Dark"}).Label("Theme").Disabled(func() bool { return settingDisabled(data(), SettingTheme) }).OnChange(func() {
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
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep value in a *ui.Signal and pass it
			chosen := ui.NewSignal(value())
			ui.Watch(value, func(next, _ string) { chosen.Set(next) })
			ui.Select(chosen, []string{"Comfortable", "Compact"}).Label("Density").Disabled(func() bool { return settingDisabled(data(), SettingDensity) }).OnChange(func() {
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
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Keyboard").Style(s.FontSize(16), s.FontWeight(600), s.TextColor(s.Palette.Text))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(shortcuts) == 0 {
			ui.Text("No keyboard shortcuts are available.").Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		category := ""
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, shortcut := range shortcuts {
			if shortcut.Category != category {
				category = shortcut.Category
				ui.Text(category).Style(s.FontSize(12), s.FontWeight(650), s.TextColor(s.Palette.TextMuted))
			}
			ui.Row().Key(shortcut.ID).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(shortcut.Label).Style(s.TextColor(s.Palette.Text))
					if shortcut.Context != "" {
						ui.Text(shortcut.Context).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
				})
				if shortcut.Customizable {
					active := func() bool { return recording.Get() == shortcut.ID }
					disabled := func() bool {
						return !shortcut.Rebindable || actions.OnShortcutSave == nil || data().RebindingUnavailable && !active()
					}
					button := ui.ButtonBase().Label(fmt.Sprintf("Change shortcut for %s", shortcut.Label)).
						Tooltip("Change shortcut").Description(displayShortcutText(shortcut.Shortcut)).
						Style(s.MinWidth(96), s.Height(32), s.Padding(0, 8), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1), s.BorderColor(s.Palette.
							Border)).Disabled(disabled)
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					button.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
					button.Children(func() {
						ui.Show(active, func() { ui.Text("Press keys…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) })
						ui.Show(func() bool { return !active() }, func() { shortcutKeycaps(shortcut.Shortcut) })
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
					shortcutKeycaps(shortcut.Shortcut)
				}
			})
		}
		ui.Text("Scroll to pan, Ctrl/Cmd + scroll to zoom, and Space + drag to pan.").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func repositorySettings(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("Repository").Style(s.FontSize(16), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text("Scan for source changes or remove generated renditions.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !data.RepositoryOpen {
			ui.Text("Open a repository to use repository settings and actions.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.Field("Import files as", func() {
			value := titleCaseSetting(data.ImportMode, "Copy")
			if data.ImportMode != "move" && data.ImportMode != "link" {
				value = "Copy"
			}
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep value in a *ui.Signal and pass it
			chosen := ui.NewSignal(value)
			ui.Select(chosen, []string{"Copy", "Move", "Link"}).Label("Import files as").Disabled(settingDisabled(data, SettingImportMode)).OnChange(func() {
				if actions.OnImportModeChange != nil {
					actions.OnImportModeChange(strings.ToLower(chosen.Get()))
				}
			})
			settingStatus(data, SettingImportMode, "Import files as")
		})
		ui.Text("Applies when importing from the desktop file picker. Clipboard import copies unless marked as cut.").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Field("View layout width", func() {
			value := data.ViewLayoutWidth
			if value == "" {
				value = "Use canvas width"
			}
			options := []string{"Use canvas width", "1200", "1800", "2400"}
			if data.ViewLayoutWidth != "" && !containsString(options, data.ViewLayoutWidth) {
				options = append(options, data.ViewLayoutWidth)
			}
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep value in a *ui.Signal and pass it
			chosen := ui.NewSignal(value)
			ui.Select(chosen, options).Label("View layout width").Disabled(settingDisabled(data, SettingViewLayoutWidth)).OnChange(func() {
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
		ui.Text("Controls how View arranges components. The canvas width is sampled when arranging.").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Field("Group spacing", func() {
			value := normalizeGroupSpacing(data.GroupSpacing)
			if value == "120" {
				value = "120 (default)"
			}
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep value in a *ui.Signal and pass it
			chosen := ui.NewSignal(value)
			ui.Select(chosen, []string{"60", "120 (default)", "180", "240"}).Label("Group spacing").Disabled(settingDisabled(data, SettingGroupSpacing)).OnChange(func() {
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
		ui.Text("Space between groups in canvas units. Applies the next time you arrange View or the whole canvas in Edit.").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			rescan := ui.Button("Rescan repository").Style(s.Height(32), s.Padding(0, 10), s.FontSize(12)).
				Disabled(data.BusyOperation != "" || actions.OnRescan == nil)
			if data.BusyOperation == "rescan" {
				rescan.Label("Rescanning…")
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			rescan.OnClick(func() {
				if actions.OnRescan != nil {
					actions.OnRescan()
				}
			})
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			invalidate := ui.Button("Invalidate cache").Style(s.Height(32), s.Padding(0, 10), s.FontSize(12), s.TextColor(s.Palette.Danger)).
				Ref(&state.cacheOpener).Disabled(data.BusyOperation != "" || actions.OnInvalidateCache == nil)
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			invalidate.OnClick(func() {
				if actions.OnInvalidateCache != nil {
					state.cacheConfirm.Set(true)
				}
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if data.BusyOperation == "rescan" {
			ui.Text("Rescanning repository…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		} else if data.BusyOperation == "invalidate" {
			ui.Text("Removing generated renditions…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if data.Feedback != "" {
			ui.Text(data.Feedback).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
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
