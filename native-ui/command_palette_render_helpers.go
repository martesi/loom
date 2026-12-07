package nativeui

import "github.com/egoist/mygo/ui"

func paletteStatus(c *ui.Context, text string, theme *ui.Theme) {
	ui.Text(c, text).Role(ui.RoleStatus).Padding(4, 0).TextColor(theme.TextMuted)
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
