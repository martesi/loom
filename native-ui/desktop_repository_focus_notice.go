package nativeui

import (
	"fmt"
	"time"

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

func renderRepositoryFocusNotice(c *ui.Context, notice *repositoryFocusNotice, theme *ui.Theme) {
	if notice == nil {
		return
	}
	ui.Column(c.Key("repository-focus-notice")).Absolute().ZIndex(31).IgnoreInput(true).
		Right(16).Bottom(16).Width(320).Gap(2).Padding(12, 14).Radius(6).
		Background(theme.Text).Border(1, theme.TextMuted).Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, .16)).
		Children(func() {
			title := ui.Text(c, repositoryFocusNoticeTitle).Role(ui.RoleStatus).FontSize(12.5).FontWeight(600).TextColor(theme.Background)
			if notice.name != "" {
				detail := fmt.Sprintf("Focused the window showing \"%s\".", notice.name)
				title.Description(detail)
				ui.Text(c, detail).FontSize(11.5).TextColor(theme.Background.Alpha(.7)).SingleLine().Ellipsis("…")
			}
		})
}
