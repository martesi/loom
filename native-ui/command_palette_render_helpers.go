package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func paletteStatus(text string, theme *ui.Theme) {
	// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(text).Role(ui.RoleStatus).Style(s.Padding(4, 0), s.TextColor(theme.TextMuted))
}

func paletteOwnerCurrent(data CommandPaletteData, actions CommandPaletteActions) bool {
	if !data.OwnerGenerationRequired {
		return true
	}
	return data.OwnerGeneration != 0 && actions.CurrentOwnerGeneration != nil &&
		actions.CurrentOwnerGeneration() == data.OwnerGeneration
}

func titleForPalette(assetMode, shortcutsOnly bool) string {
	if assetMode {
		return "Repository assets"
	}
	if shortcutsOnly {
		return "Keyboard shortcuts"
	}
	return "Command palette"
}
