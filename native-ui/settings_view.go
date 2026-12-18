package nativeui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

// SettingsSnapshot is presentation data supplied by the caller. SettingsView
// never reads or writes storage; every change is returned through Actions.
type SettingsSnapshot struct {
	Theme                 string
	PreviewCacheBytes     int64
	ImportMode            string
	CompressionCopyAction service.CompressionCopyAction
	ViewLayoutWidth       string
	GroupSpacing          string
	RepositoryOpen        bool
	BusyOperation         string
	Feedback              string
	Shortcuts             []SettingsShortcut
	Availability          map[SettingKey]SettingAvailability
	StorageFailed         bool
	RebindingUnavailable  bool
	ShortcutFeedback      string
}

type SettingKey string

const (
	SettingTheme                 SettingKey = "theme"
	SettingPreviewCache          SettingKey = "preview_cache"
	SettingImportMode            SettingKey = "import_mode"
	SettingCompressionCopyAction SettingKey = "compression_copy_action"
	SettingViewLayoutWidth       SettingKey = "view_layout_width"
	SettingGroupSpacing          SettingKey = "group_spacing"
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
	ConfirmCacheInvalidation bool
	cacheOpener              ui.Element
	cacheConfirm             *ui.Signal[bool]
	restoreCacheOpener       bool
	recordingShortcut        string
	recordingKey             ui.Key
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
	OnThemeChange                 func(string)
	OnPreviewCacheChange          func(string)
	OnImportModeChange            func(string)
	OnCompressionCopyActionChange func(string)
	OnViewLayoutWidthChange       func(string)
	OnGroupSpacingChange          func(string)
	OnShortcutSave                func(string, shortcutChord)
	ShortcutSaving                func() bool
	OnRescan                      func()
	OnInvalidateCache             func()
}

// SettingsView renders the repository, app and shortcut pages using only
// injected data and actions. The returned view owns only transient tab state.
func SettingsView(data *SettingsSnapshot, actions SettingsActions) func() {
	return SettingsViewWithState(data, actions, &SettingsViewState{})
}

// SettingsViewWithState keeps tab and nested-confirmation state with its host.
// The host can select an initial tab before opening the persistent view.
func SettingsViewWithState(data *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) func() {
	return settingsViewWithSnapshot(func() *SettingsSnapshot { return data }, actions, state)
}

func settingsViewWithSnapshot(data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState) func() {
	if state == nil {
		state = &SettingsViewState{}
	}
	return func() { settingsContent(data, actions, state, nil) }
}

func settingsContent(data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, closeDialog func()) {
	c := ui.Current()
	card := func() s.Color { return canvasShellCard(c.Theme()) }
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(card)).Children(func() {
		state.cacheConfirm = ui.NewSignal(state.ConfirmCacheInvalidation)
		settingsSections(data, actions, state, closeDialog)
		ui.Effect(func() {
			open := state.cacheConfirm.Get()
			if state.ConfirmCacheInvalidation && !open && state.cacheOpener.Valid() {
				state.cacheOpener.Focus(ui.FocusOptions{PreventScroll: true})
			}
			state.ConfirmCacheInvalidation = open
		})
		ui.DialogBase(state.cacheConfirm, func(_, panel ui.Element) {
			const title = "Invalidate generated renditions?"
			width := func() float32 { return min(448, max(0, c.Size().Get().Width-32)) }
			panel.Label(title).Style(s.Width(width), s.Padding(20), s.Gap(8), s.Radius(8), s.Background(card), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Color: s.RGBA(0, 0, 0, .18)})).Children(func() {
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

var settingsFolderIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
var settingsSunIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32l1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32l1.41-1.41" stroke-linecap="round"/></svg>`))

func settingsSections(data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, closeDialog func()) {
	c := ui.Current()
	active := ui.NewSignal(state.ActiveTab)
	recording := ui.NewSignal(state.recordingShortcut)
	bind := func(item ui.Element, index int) {
		ui.Effect(func() {
			if active.Get() == index {
				item.Current(ui.CurrentPage)
			} else {
				item.Current(ui.CurrentNone)
			}
		})
		item.OnClick(func() {
			state.cancelShortcutRecording()
			recording.Set("")
			state.ActiveTab = index
			active.Set(index)
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(53), s.Padding(0, 20), s.Gap(12), s.Align(s.Center), s.BorderColor(s.Palette.Border.Alpha(.5)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text("Settings").Role(ui.RoleHeading).Level(2).Style(s.FontSize(14), s.FontWeight(600))
		ui.Spacer().Style(s.Grow(1))
		shortcuts := ui.ButtonBase().Label("Keyboard Shortcuts").Style(s.Padding(4, 8), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover)))
		shortcuts.Children(func() { ui.Text("Keyboard Shortcuts").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) })
		bind(shortcuts, settingsTabKeyboard)
		if closeDialog != nil {
			close := ui.ButtonBase().Label("Close settings").Style(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(8), s.Hover(s.Background(s.Palette.SurfaceHover)))
			close.Children(func() {
				ui.Icon(settingsCloseIcon).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted)).AccessHidden(true)
			})
			close.OnClick(closeDialog)
		}
	})
	wide := func() bool { return closeDialog != nil || c.Size().Get().Width >= 640 }
	wideStyle := func(a, b s.Attr) s.Attr {
		return s.Dynamic(func() s.Attr {
			if wide() {
				return a
			}
			return b
		})
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), wideStyle(s.Direction(s.Horizontal), s.Direction(s.Vertical)))
	row.Children(func() {
		rail := ui.Column().Role(ui.RoleNavigation).Label("Settings sections").Style(s.Padding(12), s.Gap(4), s.NoShrink(true), s.Background(s.Palette.TextMuted.Alpha(.035)), s.BorderColor(s.Palette.Border.Alpha(.5)))
		rail.Style(wideStyle(s.Of(s.Width(176), s.Height(s.Fill), s.BorderWidth(0, 1, 0, 0)),
			s.Of(s.Width(s.Fill), s.Direction(s.Horizontal))))
		rail.Children(func() {
			for index, label := range []string{"Repository", "App"} {
				chosen := func() bool { return active.Get() == index }
				item := ui.ButtonBase().Label(label).Style(s.Height(37), s.Padding(0, 10), s.Radius(8), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(8), s.BorderWidth(1),
					s.Background(func() s.Color {
						if chosen() {
							return canvasShellCard(c.Theme())
						}
						return s.Transparent
					}),
					s.BorderColor(func() s.Color {
						if chosen() {
							return s.Palette.Border
						}
						return s.Transparent
					}),
					s.Hover(s.Background(s.Palette.SurfaceHover)))
				item.Style(wideStyle(s.Width(s.Fill), s.Width(s.Auto)))
				item.Children(func() {
					icon := settingsFolderIcon
					if index == settingsTabAppearance {
						icon = settingsSunIcon
					}
					ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color {
						if chosen() {
							return s.Palette.Accent
						}
						return s.Palette.TextMuted
					})).AccessHidden(true)
					ui.Text(label).Style(s.FontSize(13), s.FontWeight(func() s.Weight {
						if chosen() {
							return 600
						}
						return 500
					}), s.SingleLine(true))
				})
				bind(item, index)
			}
		})
		// Mount only the selected page. Each gets a fresh scroll origin and
		// keyboard traversal never reaches controls on another page.
		ui.DynamicOn(active.Get, func(tab int) {
			scroll := ui.ScrollView().Label("Settings content").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.MinHeight(0))
			scroll.Style(wideStyle(s.Height(s.Fill), s.Width(s.Fill)))
			scroll.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(16, 24), s.Gap(10)).Children(func() {
					ui.Show(func() bool { return data().StorageFailed }, func() {
						ui.Text("Some settings are unavailable or unsaved.").Role(ui.RoleStatus).Style(s.TextColor(s.Palette.Danger))
					})
					switch tab {
					case settingsTabRepository:
						ui.DynamicOn(data, func(snapshot *SettingsSnapshot) { repositorySettings(snapshot, actions, state) })
					case settingsTabAppearance:
						appSettings(data, actions)
					case settingsTabKeyboard:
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
					}
				})
			})
		})
	})
}

func appSettings(data func() *SettingsSnapshot, actions SettingsActions) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Text("App").Role(ui.RoleHeading).Style(s.FontSize(14), s.LineHeight(1.43), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text("Appearance").Role(ui.RoleHeading).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text("Saved for your user account on this device. Applies across repositories.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Field("Theme", func() {
			value := func() string { return titleCaseSetting(data().Theme, "System") }
			chosen := ui.NewSignal(ui.Untrack(value))
			ui.Watch(value, func(next, _ string) { chosen.Set(next) })
			settingsSelect(chosen, []string{"System", "Light", "Dark"}).Label("Theme").Style(settingsSelectStyle(32, 6)).Disabled(func() bool { return settingDisabled(data(), SettingTheme) }).OnChange(func() {
				if actions.OnThemeChange != nil {
					actions.OnThemeChange(strings.ToLower(chosen.Get()))
				}
			})
			ui.DynamicOn(func() SettingAvailability { return data().Availability[SettingTheme] }, func(availability SettingAvailability) {
				settingStatus(availability, "Theme")
			})
		})
		previewCacheSettings(data, actions)
	})
}

func (state *SettingsViewState) cancelShortcutRecording() {
	state.recordingShortcut = ""
	state.recordingKey = ui.KeyUnknown
	state.pendingShortcut = shortcutChord{}
}

func keyboardSettings(shortcuts []SettingsShortcut, data func() *SettingsSnapshot, actions SettingsActions, state *SettingsViewState, recording *ui.Signal[string]) {
	windowActive := ui.Current().WindowActive()
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text("Keyboard Shortcuts").Role(ui.RoleHeading).Style(s.FontSize(14), s.LineHeight(1.43), s.Margin(0, 0, 8, 0), s.FontWeight(600), s.TextColor(s.Palette.Text))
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
							return "Release the shortcut key to record. Press Escape to cancel."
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
					ui.Watch(func() bool { return button.Focused() && windowActive.Get() }, func(focused, _ bool) {
						if !focused && active() {
							state.recordingKey = ui.KeyUnknown
						}
					})
					button.OnKey(func(event ui.KeyEvent) bool {
						if !active() {
							return false
						}
						if event.Key == ui.KeyEscape {
							stop()
						} else if !event.Repeat && event.Key != ui.KeyUnknown {
							state.recordingKey = event.Key
						}
						return true
					}).OnKeyUp(func(event ui.KeyEvent) bool {
						if !active() || !windowActive.Get() || event.Key == ui.KeyUnknown || event.Key != state.recordingKey {
							return false
						}
						state.recordingKey = ui.KeyUnknown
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
		ui.Text("Applies only to the open repository.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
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
					Style(settingsSelectStyle(38, 8), s.Padding(0, 12), s.FontSize(13), s.Width(s.Fit), s.MinWidth(0), s.BorderColor(s.Palette.Border)).
					Disabled(settingDisabled(data, SettingImportMode)).
					OnChange(func() {
						if actions.OnImportModeChange != nil {
							actions.OnImportModeChange(strings.ToLower(chosen.Get()))
						}
					})
				settingStatus(data.Availability[SettingImportMode], "Import files as")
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
				settingsSelect(chosen, options).Label("View layout width").Style(settingsSelectStyle(38, 19)).Disabled(settingDisabled(data, SettingViewLayoutWidth)).OnChange(func() {
					if actions.OnViewLayoutWidthChange != nil {
						if chosen.Get() == "Use canvas width" {
							actions.OnViewLayoutWidthChange("")
						} else {
							actions.OnViewLayoutWidthChange(chosen.Get())
						}
					}
				})
				settingStatus(data.Availability[SettingViewLayoutWidth], "View layout width")
			})
		settingsRepositoryField("Group spacing", 0,
			"Space between groups in canvas units. Applies the next time you auto-arrange View or the whole canvas in Edit.", func() {
				value := normalizeGroupSpacing(data.GroupSpacing)
				if value == "120" {
					value = "120 (default)"
				}
				chosen := ui.NewSignal(value)
				settingsSelect(chosen, []string{"60", "120 (default)", "180", "240"}).Label("Group spacing").Style(settingsSelectStyle(38, 19)).Disabled(settingDisabled(data, SettingGroupSpacing)).OnChange(func() {
					raw := chosen.Get()
					if actions.OnGroupSpacingChange != nil {
						if raw == "120 (default)" {
							raw = ""
						}
						actions.OnGroupSpacingChange(raw)
					}
				})
				settingStatus(data.Availability[SettingGroupSpacing], "Group spacing")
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
			} else if data.BusyOperation == "mode-switch" {
				settingsRepositoryStatus("Switching Canvas mode…")
			}
			if data.Feedback != "" {
				settingsRepositoryStatus(data.Feedback)
			}
		})
		const conflictLabel = "Action when file exists"
		settingsRepositoryField(conflictLabel, 4, "When creating a compressed copy. Replace affects the destination, not the original.", func() {
			labels := []string{"Ask", "Replace", "Keep both"}
			values := []service.CompressionCopyAction{service.CompressionAsk, service.CompressionReplace, service.CompressionKeepBoth}
			i := max(0, slices.Index(values, data.CompressionCopyAction))
			chosen := ui.NewSignal(labels[i])
			settingsSelect(chosen, labels).Label(conflictLabel).
				Style(settingsSelectStyle(38, 8), s.Padding(0, 12), s.FontSize(13), s.Width(s.Fit), s.MinWidth(0), s.BorderColor(s.Palette.Border)).
				Disabled(settingDisabled(data, SettingCompressionCopyAction)).OnChange(func() {
				if i := slices.Index(labels, chosen.Peek()); i >= 0 && actions.OnCompressionCopyActionChange != nil {
					actions.OnCompressionCopyActionChange(string(values[i]))
				}
			})
			settingStatus(data.Availability[SettingCompressionCopyAction], conflictLabel)
		})
	})
}

func settingsRepositoryField(label string, after float32, help string, control func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Margin(0, 0, after, 0)).Children(func() {
		ui.Field(label, control).Style(s.Gap(6))
		ui.Text(help).Style(s.FontSize(12), s.LineHeight(1.62), s.TextColor(s.Palette.TextMuted))
	})
}

func settingsSelect(selected *ui.Signal[string], options []string) ui.Element {
	c := ui.Current()
	selectParts := ui.SelectBase(selected)
	trigger := selectParts.Trigger.Value(selected).Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6),
		s.BorderWidth(1), s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	trigger.Children(func() {
		ui.Text(selected).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			p.Icon(chevronDownIcon, bounds, p.Theme().TextMuted)
		})
	})
	selectParts.Popup(func(panel ui.Element) {
		panel.Style(s.Width(s.Fit), s.MinWidth(0), s.MaxHeight(384), s.Padding(4, 0), s.Radius(6),
			s.Background(func() s.Color { return canvasShellCard(c.Theme()) }), s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, .10)),
			s.Overflow(s.Scroll), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .16)}))
		for _, option := range options {
			selectParts.Item(option).Label(option).Style(
				s.Width(s.Fill), s.Height(30.75), s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(0, 10),
				s.Gap(8), s.Radius(4), s.FontSize(12.5), s.Dynamic(func() s.Attr { return s.Focused(s.Background(settingsOptionFocusBackground(c.Theme()))) }),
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
	c := ui.Current()
	return s.Of(s.Height(height), s.Padding(0, 14), s.Radius(radius), s.FontSize(13),
		s.FontWeight(500), s.Background(func() s.Color { return canvasShellCard(c.Theme()) }), s.BorderColor(s.RGBA(0, 0, 0, .15)))
}

func settingsRepositoryStatus(message string) {
	ui.Text(message).Role(ui.RoleStatus).Style(s.FontSize(12), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted))
}

func settingDisabled(data *SettingsSnapshot, key SettingKey) bool {
	state := data.Availability[key]
	return key != SettingTheme && key != SettingPreviewCache && data.BusyOperation == "mode-switch" ||
		state.Loading || state.Saving || state.LoadFailed || state.Unavailable
}

func normalizeGroupSpacing(value string) string {
	switch value {
	case "60", "120", "180", "240":
		return value
	default:
		return "120"
	}
}

func settingStatus(state SettingAvailability, label string) {
	message := ""
	switch {
	case state.Loading:
		message = "Loading " + label + "…"
	case state.Saving:
		message = "Saving " + label + "…"
	case state.LoadFailed:
		message = "Could not load the " + label + " setting."
	case state.SaveFailed:
		message = "The previous " + label + " value is still in use."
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

func settingsOptionFocusBackground(theme *ui.Theme) s.Color {
	if theme.Dark {
		return s.RGBA(0, 103, 198, .15)
	}
	return s.RGB(234, 243, 252)
}
