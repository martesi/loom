package nativeui

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const repositoryFocusNoticeTitle = "Switched to existing window"

type repositoryFocusNotice struct {
	name    string
	session uint64
}

func (d *Desktop) repositoryFocusNoticeOnUI() *repositoryFocusNotice {
	if notice := d.windowFocusNotice; notice != nil && notice.session == d.repositorySessionID {
		return notice
	}
	return nil
}

func (d *Desktop) showRepositoryFocusNoticeOnUI(name string, session uint64) {
	notice := &repositoryFocusNotice{name: name, session: session}
	d.windowFocusNotice = notice
	d.deferUIEffect(d.dispatcher.Invalidate)
	// Wails uses the Base UI default duration of five seconds.
	time.AfterFunc(5*time.Second, func() {
		d.runOnUI(func() {
			if !d.closed && d.windowFocusNotice == notice {
				d.windowFocusNotice = nil
				d.deferUIEffect(d.dispatcher.Invalidate)
			}
		})
	})
}

func renderRepositoryFocusNotice(notice *repositoryFocusNotice, theme *ui.Theme) {
	if notice == nil {
		return
	}
	// TODO(mygo 1.0): .Background(theme.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("repository-focus-notice").Style(s.Position(s.Absolute), s.ZIndex(31), s.Right(16), s.Bottom(16), s.Width(320), s.Gap(2), s.Padding(12, 14), s.Radius(6), s.Background(theme.Text), s.BorderWidth(1), s.BorderColor(theme.TextMuted), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, .16)})).IgnoreInput(true).
		Children(func() {
			// TODO(mygo 1.0): .TextColor(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			title := ui.Text(repositoryFocusNoticeTitle).Role(ui.RoleStatus).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(theme.Background))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if notice.name != "" {
				detail := fmt.Sprintf("Focused the window showing \"%s\".", notice.name)
				title.Description(detail)
				// TODO(mygo 1.0): .TextColor(theme.Background.Alpha(.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(theme.Background.Alpha(.7)), s.SingleLine(true), s.Ellipsis("…"))
			}
		})
}

func renderWorkspaceFocusNotice(actions workspaceActions, theme *ui.Theme) {
	if actions.ReadWindowFocusNotice == nil {
		renderRepositoryFocusNotice(actions.WindowFocusNotice, theme)
		return
	}
	ui.DynamicOn(actions.ReadWindowFocusNotice, func(notice *repositoryFocusNotice) {
		renderRepositoryFocusNotice(notice, theme)
	})
}
