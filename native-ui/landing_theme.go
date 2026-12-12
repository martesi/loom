package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// landingTheme maps the Wails landing tokens without changing other native screens.
func landingTheme(base *ui.Theme) *ui.Theme {
	theme := *base
	theme.Background = s.Hex("#f3f2f1")
	theme.Surface = s.Hex("#ffffff")
	theme.SurfaceHover = s.RGBA(0, 0, 0, 0.03)
	theme.SurfacePressed = s.RGBA(0, 0, 0, 0.05)
	theme.Border = s.RGBA(0, 0, 0, 0.16)
	theme.Text = s.Hex("#18181b")
	theme.TextMuted = s.Hex("#52525b")
	theme.Accent = s.Hex("#0067c6")
	theme.AccentHover = s.Hex("#005ba8")
	theme.AccentPressed = s.Hex("#005094")
	theme.AccentText = s.Hex("#ffffff")
	theme.Radius = 4
	if base.Dark {
		theme.Background = s.Hex("#141416")
		theme.Surface = s.Hex("#18181b")
		theme.Text = s.Hex("#f4f4f5")
		theme.TextMuted = s.Hex("#a1a1aa")
	}
	return &theme
}

func landingSubtleText() s.Color {
	return s.Hex("#71717a")
}
