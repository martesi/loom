package nativeui

import (
	"errors"
	"os"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

type revealErrorNotice struct {
	title, reason string
	operation     string
	generation    uint64
	occurrence    uint64
	trigger       ui.Element
}

var actionNoticeSequence atomic.Uint64

func (n revealErrorNotice) newOccurrence() revealErrorNotice {
	n.occurrence = actionNoticeSequence.Add(1)
	return n
}

func (n revealErrorNotice) visible() bool { return n.reason != "" }

func (d *Desktop) currentWorkspaceRevealNotice() revealErrorNotice {
	n := d.revealNotice.Get()
	if n.generation != d.generation || d.loading || d.lightbox != nil {
		return revealErrorNotice{}
	}
	return n
}

const (
	revealErrorTitle    = "Couldn’t reveal file"
	actionNoticeTimeout = 10 * time.Second
)

var revealErrorIcon = lightboxIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 8v4.5m0 3.5h.01"/>`)

type errorNoticeContent struct {
	title, reason string
	occurrence    uint64
}

func (n revealErrorNotice) content() errorNoticeContent {
	title := n.title
	if title == "" {
		title = revealErrorTitle
	}
	return errorNoticeContent{title, n.reason, n.occurrence}
}

func revealFailureReason(err error) string {
	switch {
	case errors.Is(err, service.ErrStaleImagePath):
		return "The source file is no longer available."
	case errors.Is(err, os.ErrPermission):
		return "The folder couldn’t be opened. Check its permissions."
	default:
		return "The file manager couldn’t open the folder."
	}
}

func (d *Desktop) dismissWorkspaceRevealOnUI(restore bool) bool {
	if d.revealNotice == nil || d.loading || d.lightbox != nil {
		return false
	}
	notice := d.revealNotice.Peek()
	if !notice.visible() || notice.generation != d.generation {
		return false
	}
	d.revealNotice.Set(revealErrorNotice{})
	if restore {
		if notice.trigger.Valid() {
			notice.trigger.Focus(ui.FocusOptions{PreventScroll: true})
		} else {
			d.pageFocus.Focus()
		}
	}
	return true
}

func errorNotice(read func() errorNoticeContent, width func() float32, dark func() bool, preview bool, dismiss func(bool)) {
	c := ui.Current()
	var notice errorNoticeContent
	var hovered, focused bool
	var remaining time.Duration
	var started time.Time
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	refreshTimer := func() {
		if notice.reason == "" {
			return
		}
		if hovered || focused {
			if cancel != nil {
				remaining = max(0, remaining-c.Now().Sub(started))
				stop()
			}
			return
		}
		if cancel == nil {
			started = c.Now()
			current := notice
			cancel = c.After(remaining, func() {
				cancel = nil
				if !hovered && !focused && read() == current {
					dismiss(false)
				}
			})
		}
	}
	ui.OnCleanup(stop)
	ui.Watch(read, func(next, _ errorNoticeContent) {
		stop()
		notice, remaining = next, actionNoticeTimeout
		if notice.reason == "" {
			hovered, focused = false, false
		}
		refreshTimer()
	})
	titleText := func() string { return read().title }
	reason := func() string { return read().reason }
	ui.Show(func() bool { return reason() != "" }, func() {
		transition := &ui.Transition{
			Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)},
			Opacity:   true, Pose: true, ExitDuration: 140 * time.Millisecond, ExitEase: ui.CubicBezier(.42, 0, 1, 1),
		}
		enter := style.Enter(style.Opacity(0), style.Y(8), style.Scale(.98))
		if ui.Untrack(func() bool { return c.Preferences().ReduceMotion }) {
			transition.Animation.Duration = 120 * time.Millisecond
			transition.ExitDuration = 120 * time.Millisecond
			enter = style.Enter(style.Opacity(0))
		}
		col := func(light, deep style.Color) func() style.Color {
			return func() style.Color {
				if dark() {
					return deep
				}
				return light
			}
		}
		bg := col(style.RGBA(255, 255, 255, 1), style.RGBA(28, 28, 30, 1))
		outline := col(style.RGBA(226, 232, 240, 1), style.RGBA(39, 39, 42, 1))
		title := col(style.RGBA(15, 23, 42, 1), style.RGBA(244, 244, 245, 1))
		body := col(style.RGBA(71, 85, 105, 1), style.RGBA(161, 161, 170, 1))
		badge := col(style.RGBA(254, 242, 242, 1), style.RGBA(239, 68, 68, .15))
		red := col(style.RGBA(220, 38, 38, 1), style.RGBA(248, 113, 113, 1))
		hover := style.RGBA(128, 128, 128, .14)
		badgeBorder := col(style.RGBA(254, 202, 202, .8), style.RGBA(239, 68, 68, .3))
		ui.Row().Role(ui.RoleGroup).Label("Action failure").PassThrough(func() bool { return reason() == "" }).OnHover(func(in bool) {
			hovered = in
			refreshTimer()
		}).Style(style.Position(style.Absolute), style.Right(16), style.Bottom(func() float32 {
			if !preview && width() < 820 {
				if titleText() == pendingLinkFailureTitle {
					return 112 // Leave room below the card for Popover C.
				}
				return 60
			}
			return 16
		}), style.Width(func() float32 { return max(0, min(328, width()-32)) }),
			ui.Animate(transition), enter, style.Exit(style.Opacity(0)),
			style.Padding(10, 14), style.Gap(10), style.Align(style.Start), style.Radius(12),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(outline), style.ZIndex(40),
			style.Shadow(func() style.BoxShadow {
				if dark() {
					return style.BoxShadow{Y: 12, Blur: 28, Color: style.RGBA(0, 0, 0, .5)}
				}
				return style.BoxShadow{Y: 8, Blur: 24, Color: style.RGBA(15, 23, 42, .12)}
			})).Children(func() {
			ui.Box().Role(ui.RoleNone).Style(style.Width(24), style.Height(24), style.NoShrink(true),
				style.Radius(6), style.Background(badge), style.BorderWidth(1), style.BorderColor(badgeBorder), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(revealErrorIcon).Style(style.Width(14), style.Height(14), style.TextColor(red))
			})
			ui.Column().Role(ui.RoleAlert).Label(titleText).Description(reason).
				Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(titleText).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(title))
				ui.Text(reason).Style(style.FontSize(11.5), style.TextColor(body))
			})
			close := ui.ButtonBase().Label("Dismiss notification").Style(style.Width(28), style.Height(28), style.NoShrink(true),
				style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(hover)))
			close.Children(func() { ui.Icon(lightboxCloseIcon).Style(style.Width(14), style.Height(14), style.TextColor(body)) })
			close.OnFocus(func(in bool) {
				focused = in
				refreshTimer()
			}).OnClick(func() { dismiss(true) }).OnKey(func(e ui.KeyEvent) bool {
				if e.Key != ui.KeyEscape || e.Mods != 0 {
					return false
				}
				dismiss(true)
				return true
			})
		})
	})
}
