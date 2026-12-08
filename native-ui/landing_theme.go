package nativeui

import "github.com/egoist/mygo/ui"

// landingTheme maps the Wails landing tokens without changing other native screens.
func landingTheme(base *ui.Theme) *ui.Theme {
	theme := *base
	theme.Background = ui.Hex("#f3f2f1")
	theme.Surface = ui.Hex("#ffffff")
	theme.SurfaceHover = ui.RGBA(0, 0, 0, 0.03)
	theme.SurfacePressed = ui.RGBA(0, 0, 0, 0.05)
	theme.Border = ui.RGBA(0, 0, 0, 0.16)
	theme.Text = ui.Hex("#18181b")
	theme.TextMuted = ui.Hex("#52525b")
	theme.Accent = ui.Hex("#0067c6")
	theme.AccentHover = ui.Hex("#005ba8")
	theme.AccentPressed = ui.Hex("#005094")
	theme.AccentText = ui.Hex("#ffffff")
	theme.Radius = 4
	if base.Dark {
		theme.Background = ui.Hex("#141416")
		theme.Surface = ui.Hex("#18181b")
		theme.Text = ui.Hex("#f4f4f5")
		theme.TextMuted = ui.Hex("#a1a1aa")
	}
	return &theme
}

func landingSubtleText() ui.Color {
	return ui.Hex("#71717a")
}
