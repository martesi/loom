package nativeui

import "github.com/egoist/mygo/ui"

// The Wails palette uses Lucide Search and Command icons.
var (
	paletteSearchIcon  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21 21-4.34-4.34"/><circle cx="11" cy="11" r="8"/></svg>`))
	paletteCommandIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 6v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3"/></svg>`))
)

func paletteCardBackground(theme *ui.Theme) ui.Color {
	if theme.Dark {
		return ui.RGB(24, 24, 27)
	}
	return ui.RGB(255, 255, 255)
}

func paletteActiveBackground(theme *ui.Theme) ui.Color {
	if theme.Dark {
		return ui.RGBA(0, 103, 198, .15)
	}
	return ui.RGB(234, 243, 252)
}

func paletteKeyboardFooter(c *ui.Context, shortcutsOnly bool) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Padding(6, 16).Gap(12).AlignItems(ui.Center).Shrink(0).
		BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
		paletteKeyHint(c, "Navigate", "↑", "↓")
		paletteKeyHint(c, "Run", "↵")
		paletteKeyHint(c, "Close", "Esc")
		if !shortcutsOnly {
			ui.Spacer(c).Grow(1)
			paletteKeyHint(c, "Help", "?")
		}
	})
}

func paletteKeyHint(c *ui.Context, label string, keys ...string) {
	theme := c.Theme()
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		for _, key := range keys {
			ui.Text(c, key).FontSize(10).TextColor(theme.TextMuted).
				MinWidth(20).Height(20).Padding(0, 4).TextAlign(ui.Center).Radius(4).Background(theme.SurfaceHover)
		}
		ui.Text(c, label).FontSize(10).TextColor(theme.TextMuted)
	})
}
