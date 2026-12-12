package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// The Wails palette uses Lucide Search and Command icons.
)

var (
	paletteSearchIcon  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21 21-4.34-4.34"/><circle cx="11" cy="11" r="8"/></svg>`))
	paletteCommandIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 6v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3"/></svg>`))
)

func paletteCardBackground(theme *ui.Theme) s.Color {
	if theme.Dark {
		return s.RGB(24, 24, 27)
	}
	return s.RGB(255, 255, 255)
}

func paletteActiveBackground(theme *ui.Theme) s.Color {
	if theme.Dark {
		return s.RGBA(0, 103, 198, .15)
	}
	return s.RGB(234, 243, 252)
}

func paletteKeyboardFooter(shortcutsOnly bool) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, 16), s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.BorderColor(s.Palette.
		Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		paletteKeyHint("Navigate", "↑", "↓")
		paletteKeyHint("Run", "↵")
		paletteKeyHint("Close", "Esc")
		if !shortcutsOnly {
			ui.Spacer().Style(s.Grow(1))
			paletteKeyHint("Help", "?")
		}
	})
}

func paletteKeyHint(label string, keys ...string) {
	ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		for _, key := range keys {
			ui.Text(key).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MinWidth(20), s.Height(20), s.Padding(0, 4), s.TextAlign(s.Center), s.Radius(4), s.Background(s.Palette.
				SurfaceHover))
		}
		ui.Text(label).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	})
}
