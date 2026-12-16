package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

type revealErrorNotice struct {
	filename   string
	generation uint64
	trigger    ui.Element
}

func (n revealErrorNotice) visible() bool { return n.filename != "" }

func (d *Desktop) currentWorkspaceRevealNotice() revealErrorNotice {
	n := d.revealNotice.Get()
	if n.generation != d.generation || d.loading {
		return revealErrorNotice{}
	}
	return n
}

const revealErrorTitle = "File no longer available"

var revealErrorIcon = lightboxIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 8v4.5m0 3.5h.01"/>`)

type errorNoticeContent struct {
	title, reason string
	spans         []ui.Span
}

func (n revealErrorNotice) content(compact bool) errorNoticeContent {
	if !n.visible() {
		return errorNoticeContent{}
	}
	if compact {
		return errorNoticeContent{title: revealErrorTitle, reason: "Could not show the file in its folder. Check that it’s still available."}
	}
	const lead, tail = "Could not show ", " in its folder. Check that it’s still available."
	return errorNoticeContent{revealErrorTitle, lead + n.filename + tail, []ui.Span{
		{Text: lead},
		{Text: n.filename, Style: style.Of(style.Font("monospace"), style.FontSize(11))},
		{Text: tail},
	}}
}

func renderRevealErrorNotice(read func() revealErrorNotice, width func() float32, dark func() bool, preview bool, dismiss func(bool)) {
	errorNotice(func() errorNoticeContent { return read().content(width() < 820) }, width, dark, preview, dismiss)
}

func errorNotice(read func() errorNoticeContent, width func() float32, dark func() bool, preview bool, dismiss func(bool)) {
	c := ui.Current()
	titleText := func() string { return read().title }
	reason := func() string { return read().reason }
	ui.Show(func() bool { return reason() != "" }, func() {
		transition := &ui.Transition{
			Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)},
			Opacity:   true, Pose: true, ExitDuration: 140 * time.Millisecond, ExitEase: ui.CubicBezier(.42, 0, 1, 1),
		}
		enter := style.Enter(style.Opacity(0), style.Y(8), style.Scale(.98))
		if c.Preferences().ReduceMotion {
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
		compact := func() bool { return width() < 820 }
		maxWidth := func() float32 {
			if compact() {
				if preview {
					return 340
				}
				return 316
			}
			return 332
		}
		ui.Row().Role(ui.RoleAlert).Label(titleText).Description(reason).Style(style.Position(style.Absolute), style.Right(16), style.Bottom(func() float32 {
			if !preview && width() < 820 {
				return 60
			}
			return 16
		}), style.Width(func() float32 { return max(0, min(maxWidth(), width()-32)) }),
			ui.Animate(transition), enter, style.Exit(style.Opacity(0)),
			style.Padding(12, 14), style.When(compact, style.Padding(10, 14)), style.Gap(10), style.Align(style.Start), style.Radius(12),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(outline), style.ZIndex(40),
			style.Shadow(func() style.BoxShadow {
				if dark() {
					return style.BoxShadow{Y: 12, Blur: 28, Color: style.RGBA(0, 0, 0, .5)}
				}
				return style.BoxShadow{Y: 8, Blur: 24, Color: style.RGBA(15, 23, 42, .12)}
			})).Children(func() {
			ui.Box().Role(ui.RoleNone).Style(style.Width(24), style.Height(24), style.NoShrink(true),
				style.Radius(6), style.Background(badge), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(revealErrorIcon).Style(style.Width(14), style.Height(14), style.TextColor(red))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(titleText).Style(style.FontSize(12.5), style.When(compact, style.FontSize(12)), style.FontWeight(600), style.TextColor(title))
				ui.Spans(func() []ui.Span {
					n := read()
					if n.spans != nil {
						return n.spans
					}
					return []ui.Span{{Text: n.reason}}
				}).Style(style.FontSize(11.5), style.When(compact, style.FontSize(11)), style.TextColor(body))
			})
			close := ui.ButtonBase().Label("Dismiss notification").Style(style.Width(28), style.Height(28), style.NoShrink(true),
				style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(hover)))
			close.Children(func() { ui.Icon(lightboxCloseIcon).Style(style.Width(14), style.Height(14), style.TextColor(body)) })
			close.OnClick(func() { dismiss(true) }).OnKey(func(e ui.KeyEvent) bool {
				if e.Key != ui.KeyEscape || e.Mods != 0 {
					return false
				}
				dismiss(true)
				return true
			})
		})
	})
}
