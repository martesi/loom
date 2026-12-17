package nativeui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const bytesPerGB = 1_000_000_000

func parsePreviewCacheGB(value string) (int64, bool) {
	gb, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	bytes := math.Round(gb * bytesPerGB)
	if err != nil || !(bytes > 0 && bytes < math.MaxInt64) {
		return 0, false
	}
	return int64(bytes), true
}

func effectivePreviewCacheBytes(bytes int64) int64 {
	if bytes <= 0 {
		return service.DefaultNativePreviewDiskBudgetBytes
	}
	return bytes
}

func formatPreviewCacheGB(bytes int64) string {
	return strconv.FormatFloat(float64(effectivePreviewCacheBytes(bytes))/bytesPerGB, 'f', -1, 64)
}

func previewCacheSettings(data func() *SettingsSnapshot, actions SettingsActions) {
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(12, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text("Preview cache").Role(ui.RoleHeading).Style(s.FontSize(13), s.FontWeight(600))
		ui.Field("Cache limit", func() {
			saved := func() string { return formatPreviewCacheGB(data().PreviewCacheBytes) }
			draft := ui.NewSignal(ui.Untrack(saved))
			valid := func() bool {
				_, ok := parsePreviewCacheGB(draft.Get())
				return ok
			}
			commit := func() {
				value := draft.Peek()
				if _, ok := parsePreviewCacheGB(value); ok && value != saved() &&
					actions.OnPreviewCacheChange != nil && !settingDisabled(data(), SettingPreviewCache) {
					actions.OnPreviewCacheChange(value)
				}
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Width(112), s.Gap(5), s.Align(s.Center)).Children(func() {
					input := ui.TextInput(draft).OnSubmit(commit)
					input.Label("Cache limit").Style(s.Width(80), s.Height(32), s.Dynamic(func() s.Attr {
						if !valid() {
							return s.BorderColor(s.Palette.Danger)
						}
						return s.BorderColor(s.Palette.Border)
					})).Disabled(func() bool {
						return actions.OnPreviewCacheChange == nil || settingDisabled(data(), SettingPreviewCache)
					})
					ui.Watch(input.Focused, func(focused, wasFocused bool) {
						if wasFocused && !focused {
							c.Post(commit)
						}
					})
					ui.Watch(saved, func(value, _ string) { draft.Set(value) })
					ui.Text("GB").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				ui.Show(valid, func() {
					ui.Text("Default 2 GB · Saved automatically").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Show(func() bool { return !valid() }, func() {
				ui.Text(func() string {
					return fmt.Sprintf("Enter a positive number in GB (for example, 2). Saved limit (%s GB) remains active.", saved())
				}).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			})
			ui.DynamicOn(func() SettingAvailability { return data().Availability[SettingPreviewCache] }, func(state SettingAvailability) {
				settingStatus(state, "cache limit")
			})
			ui.Text("Applies to each repository. Loom removes larger previews first when the cache exceeds this limit. Originals are never deleted.").
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
}
