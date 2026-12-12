package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func arrangeControl(actions workspaceActions, theme *ui.Theme) {
	button := ui.Button("Arrange").Label("Arrange").
		Description("View: Arrange the whole canvas using the current layout settings").
		Tooltip("View: Arrange").Disabled(!actions.ArrangeEnabled)
	button.OnClick(func() {
		if actions.ArrangeEnabled && actions.Arrange != nil {
			actions.Arrange()
		}
	})
}

func arrangeStatus(actions workspaceActions, theme *ui.Theme) {
	if actions.ArrangeStatus == "" {
		return
	}
	color := theme.TextMuted
	if strings.Contains(actions.ArrangeStatus, " failed:") {
		color = theme.Danger
	}
	ui.Text(actions.ArrangeStatus).Style(s.FontSize(11), s.TextColor(color), s.SingleLine(true))
}
