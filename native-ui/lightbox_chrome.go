package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *Desktop) renderLightboxChrome(s *lightboxState, model func() lightboxViewSnapshot, stageWidth func() float32, open *ui.Signal[bool]) {
	// Shrink only when needed so Close and the toolbar stay reachable.
	c := ui.Current()
	buttonSize := func() float32 {
		if stageWidth() < 600 {
			return 24
		}
		return 28
	}
	enabled := func() bool { return false }
	ui.Box().Style(style.Position(style.Absolute), style.Top(16), style.Left(16)).Children(func() {
		lightboxIconButton(func() string { return "Close preview" }, "Escape", lightboxCloseIcon, func() float32 { return 36 }, 16, enabled).Ref(&s.closeTrigger).
			OnClick(func() { open.Set(false) })
	})
	ui.Row().Style(style.Position(style.Absolute), style.Top(16), style.Right(16), style.Padding(4, 9), style.Gap(3),
		style.Align(style.Center), style.Radius(32), style.BorderWidth(1), style.BorderColor(style.RGBA(39, 39, 42, 1)), style.Background(style.RGBA(28, 28, 30, .95))).
		Role(ui.RoleToolbar).Label("Preview actions").Children(func() {
		button := func(label, hint string, icon *ui.SVG, iconSize float32, disabled func() bool, fn func()) ui.Element {
			return lightboxIconButton(func() string { return label }, hint, icon, buttonSize, iconSize, disabled).
				OnClick(func() { d.runOnUI(fn) })
		}
		divider := func() {
			ui.Box().Style(style.Width(1), style.Height(20), style.Margin(0, 4), style.Background(style.RGBA(255, 255, 255, .15)))
		}
		button("Back", "", lightboxBackIcon, 16, func() bool { return !model().back }, func() { d.lightboxHistoryOnUI(true) })
		button("Forward", "", lightboxForwardIcon, 16, func() bool { return !model().forward }, func() { d.lightboxHistoryOnUI(false) })
		divider()
		noPreview := func() bool { return model().bitmap == nil }
		button("Zoom out", "−", lightboxZoomOutIcon, 16, noPreview, func() {
			s.zoomAtCenter(s.camera.zoom / lightboxZoomMultiplier)
			s.stage.Repaint()
		})
		button("Zoom in", "+", lightboxZoomInIcon, 16, noPreview, func() {
			s.zoomAtCenter(s.camera.zoom * lightboxZoomMultiplier)
			s.stage.Repaint()
		})
		noFile := func() bool { return !model().fileReady }
		button("Copy file path", "", lightboxCopyIcon, 16, noFile, func() { d.lightboxFileOnUI(s, c, false) }).Ref(&s.copyTrigger)
		button("Reveal in File Manager", "", lightboxRevealIcon, 16, noFile, func() { d.lightboxFileOnUI(s, c, true) }).Ref(&s.revealTrigger)
		infoLabel := func() string {
			if model().info {
				return "Hide info panel"
			}
			return "Show info panel"
		}
		lightboxIconButton(infoLabel, "I", lightboxInfoIcon, buttonSize, 16, enabled).
			Role(ui.RoleToggleButton).Checked(func() bool { return model().info }).
			Style(style.Checked(style.Background(style.RGBA(255, 255, 255, .2)))).
			OnClick(func() { d.runOnUI(func() { d.toggleLightboxInfoOnUI(s) }) })
	})
	for _, step := range []int{-1, 1} {
		label, hint, icon, edge := "Previous image", "←", lightboxPreviousIcon, style.Left(12)
		if step == 1 {
			label, hint, icon, edge = "Next image", "→", lightboxNextIcon, style.Right(12)
		}
		ui.Box().Style(style.Position(style.Absolute), edge, style.Top(func() float32 { return c.Size().Get().Height/2 - 28 })).Children(func() {
			lightboxIconButton(func() string { return label }, hint, icon, func() float32 { return 56 }, 28, func() bool { return !model().previous }).
				Style(style.Background(style.RGBA(0, 0, 0, .55)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .15))).
				OnClick(func() {
					d.runOnUI(func() {
						if d.lightbox == s {
							d.stepLightboxOnUI(step)
						}
					})
				})
		})
	}
	ui.Show(func() bool { return model().thumbnailOnly }, func() {
		anchor := func() ui.Point {
			current := model()
			stage := ui.Rect{W: stageWidth(), H: c.Size().Get().Height}
			camera := lightboxCamera{zoom: 1, sourceW: current.sourceW, sourceH: current.sourceH}
			fit := camera.imageBounds(stage)
			left := max(12, fit.X+12)
			bottom := max(12, stage.H-fit.Y-fit.H+12)
			// Reserve the alert footprint if the fitted badge can reach
			// it horizontally. Keep that position during alert dismissal.
			if left+130 > stage.W-344 {
				bottom = max(116, bottom)
			}
			return ui.Point{X: left, Y: bottom}
		}
		ui.Row().Role(ui.RoleStatus).Label("Thumbnail only").IgnoreInput(true).
			Style(style.Position(style.Absolute), style.Left(func() float32 { return anchor().X }), style.Bottom(func() float32 { return anchor().Y }),
				style.Padding(4, 10), style.Gap(6), style.Align(style.Center), style.Radius(99),
				style.Background(style.RGBA(9, 9, 11, .9)), style.BorderWidth(1), style.BorderColor(style.RGBA(63, 63, 70, .8))).
			Children(func() {
				ui.Icon(lightboxThumbnailIcon).AccessHidden(true).Style(style.Width(12), style.Height(12), style.TextColor(style.RGBA(161, 161, 170, 1)))
				ui.Text("Thumbnail only").AccessHidden(true).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(lightboxWhite))
			})
	})
	ui.Show(func() bool { return model().copyStatus != "" }, func() {
		ui.Column().Style(style.Position(style.Absolute), style.Bottom(24), style.Left(12), style.Right(12), style.Align(style.Center)).
			IgnoreInput(true).Children(func() {
			ui.Text(func() string { return model().copyStatus }).Role(ui.RoleStatus).Style(style.FontSize(12), style.Padding(8, 16), style.Radius(24),
				style.Background(style.RGBA(0, 0, 0, .7)), style.TextColor(lightboxWhite))
		})
	})
}

func lightboxIconButton(label func() string, shortcut string, icon *ui.SVG, size func() float32, iconSize float32, disabled func() bool) ui.Element {
	button := ui.ButtonBase().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Align(style.Center),
		style.Justify(style.Center), style.Radius(func() float32 { return size() / 2 }),
		style.Hover(style.Background(style.RGBA(255, 255, 255, .2)))).Label(label).
		Disabled(disabled).DimDisabled(false).FocusRingColor(lightboxWhite)
	button.Children(func() {
		ui.Icon(icon).Style(style.Width(iconSize), style.Height(iconSize), style.TextColor(func() style.Color {
			if disabled() {
				return style.RGBA(255, 255, 255, .315)
			}
			return lightboxWhite
		}))
	})
	lightboxTooltipText(button, label, shortcut)
	return button
}

func lightboxTooltip(anchor ui.Element, label, shortcut string) {
	lightboxTooltipText(anchor, func() string { return label }, shortcut)
}

func lightboxTooltipText(anchor ui.Element, label func() string, shortcut string) {
	if shortcut != "" {
		anchor.Description(shortcut)
	}
	text := func() string {
		if shortcut != "" {
			return label() + "  " + shortcut
		}
		return label()
	}
	ui.TooltipBase(anchor, text, func(tip ui.Element) {
		tip.Label(text).Style(style.Padding(6, 9), style.Radius(6), style.Background(lightboxInfoSurface),
			style.TextColor(lightboxWhite), style.FontSize(12)).
			Children(func() { ui.Text(text) })
	})
}
