package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func arrangeControl(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	button := ui.Button(c, "Arrange").Label("Arrange").
		Description("View: Arrange the whole canvas using the current layout settings").
		Tooltip("View: Arrange").Disabled(!actions.ArrangeEnabled)
	if button.Clicked() && actions.ArrangeEnabled && actions.Arrange != nil {
		actions.Arrange()
	}
}

func arrangeStatus(c *ui.Context, actions workspaceActions, theme *ui.Theme) {
	if actions.ArrangeStatus == "" {
		return
	}
	color := theme.TextMuted
	if strings.HasPrefix(actions.ArrangeStatus, "Arrange failed:") {
		color = theme.Danger
	}
	ui.Text(c, actions.ArrangeStatus).FontSize(11).TextColor(color).SingleLine()
}
