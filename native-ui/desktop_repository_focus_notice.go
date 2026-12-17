package nativeui

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const repositoryFocusNoticeTitle = "Switched to existing window"

type repositoryFocusNotice struct {
	name          string
	title, detail string
	session       uint64
}

func (d *Desktop) repositoryFocusNoticeOnUI() *repositoryFocusNotice {
	if notice := d.windowFocusNotice; notice != nil && notice.session == d.repositorySessionID {
		return notice
	}
	if d.assetTagCatalogRequest != nil && d.assetTagCatalogRequest.slow {
		return &assetTagSlowNotice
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

func renderRepositoryFocusNotice(notice *repositoryFocusNotice) {
	if notice == nil {
		return
	}
	ui.Column().Key("repository-focus-notice").Style(s.Position(s.Absolute), s.ZIndex(31), s.Right(16), s.Bottom(16), s.Width(320), s.Gap(2), s.Padding(12, 14), s.Radius(6), s.Background(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, .16)})).IgnoreInput(true).
		Children(func() {
			titleText, detail := notice.title, notice.detail
			if titleText == "" {
				titleText = repositoryFocusNoticeTitle
				if notice.name != "" {
					detail = fmt.Sprintf("Focused the window showing %q.", notice.name)
				}
			}
			title := ui.Text(titleText).Role(ui.RoleStatus).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Background))
			if detail != "" {
				title.Description(detail)
				ui.Text(detail).Style(s.FontSize(11.5), s.TextColor(s.Palette.Background.Alpha(.7)), s.SingleLine(true), s.Ellipsis("…"))
			}
		})
}

func renderWorkspaceFocusNotice(actions workspaceActions) {
	if actions.ReadWindowFocusNotice == nil {
		renderRepositoryFocusNotice(actions.WindowFocusNotice)
		return
	}
	ui.DynamicOn(actions.ReadWindowFocusNotice, func(notice *repositoryFocusNotice) {
		renderRepositoryFocusNotice(notice)
	})
}
