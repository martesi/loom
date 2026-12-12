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
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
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
	// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(actions.ArrangeStatus).Style(s.FontSize(11), s.TextColor(color), s.SingleLine(true))
}
