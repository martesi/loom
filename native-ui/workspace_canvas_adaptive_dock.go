package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	adaptiveReverseIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M7 16V4m0 0L3 8m4-4l4 4M17 8v12m0 0l4-4m-4 4l-4-4"/></svg>`))
	adaptiveChevronUp   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 15 6-6 6 6"/></svg>`))
	cancelLinkIcon      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18"/></svg>`))
	adaptiveFitIcon     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8V4m0 0h4M4 4l5 5m11-1V4m0 0h-4m4 0l-5 5M4 16v4m0 0h4m-4 0l5-5m11 5l-5-5m5 5v-4m0 4h-4"/></svg>`))
	adaptiveCenterIcon  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="3"/><path d="M12 2v3m0 14v3M2 12h3m14 0h3"/></svg>`))
	adaptiveArrangeIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 3v4M3 5h4M6 17v4m-2-2h4m5-16l2.286 6.857L21 12l-5.714 2.143L13 21l-2.286-6.857L5 12l5.714-2.143L13 3z"/></svg>`))
)

func canvasBottomDock(mode string, state canvasDockState, actions workspaceActions) {
	ctx := ui.Current()
	ui.Row().Key("canvas-dock-overlay").
		Style(s.Position(s.Absolute), s.ZIndex(25), s.Left(func() float32 { return ctx.Size().Get().Width/2 - 34 }),
			s.Bottom(12)).PassThrough(true).Children(func() {
		canvasPill("Canvas Actions", .95).Style(s.Padding(4, 6)).Children(func() {
			run := func(id string) {
				if actions.CanvasAction != nil {
					actions.CanvasAction(id)
				}
			}
			iconButton := func(label, key string, icon *ui.SVG, width, height float32, primary bool) ui.Element {
				button := ui.ButtonBase().Key(key).Label(label).
					Style(s.Width(width), s.Height(height), s.Radius(14), s.NoShrink(true))
				ink := s.Palette.Text
				if primary {
					button.Style(s.Background(s.RGB(0, 102, 204)), s.Hover(s.Background(s.RGB(0, 85, 179))))
					ink = s.Palette.AccentText
				} else {
					button.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
				}
				return button.Draw(func(p *ui.Painter, b ui.Rect) {
					side := float32(14)
					if key == "camera-menu" {
						side = 12
					}
					p.Icon(icon, ui.Rect{X: b.X + (b.W-side)/2, Y: b.Y + (b.H-side)/2, W: side, H: side}, ink)
				})
			}
			const cameraPrimaryWidth, cameraInset, cameraBorder = 28, 2, 1
			ui.Row().Key("adaptive-camera").Role(ui.RoleGroup).Label("Camera").
				Style(s.Radius(18), s.Padding(cameraInset), s.Background(s.Palette.SurfaceHover), s.BorderColor(s.Palette.Border),
					s.BorderWidth(cameraBorder), s.Align(s.Center)).Children(func() {
				label, id, glyph := "Fit View", "fit-all", adaptiveFitIcon
				if state.count > 0 {
					label, id, glyph = "Center Selection", "fit-selection", adaptiveCenterIcon
				}
				canFit := func() bool {
					if actions.CanvasAction == nil {
						return false
					}
					if actions.CanvasFitReady != nil {
						return actions.CanvasFitReady()
					}
					return state.fit || actions.Fit != nil && state.count == 0
				}
				camera := iconButton(label, "camera-primary", glyph, cameraPrimaryWidth, 28, false).
					Disabled(func() bool { return !canFit() }).OnClick(func() { run(id) })
				canvasControlHint(camera, label, canvasShortcut(actions, id), false)
				trigger := iconButton("Camera options", "camera-menu", adaptiveChevronUp, 20, 28, false)
				menu := trigger.MenuBase(ui.NewSignal(false))
				menu.Popup(func(panel ui.Element) {
					// MenuBase owns focus on the chevron. Align its panel to the group.
					panel.Label("Camera actions").Style(s.MinWidth(168), s.Padding(4), s.Radius(12), s.Gap(0),
						s.Translate(-(cameraPrimaryWidth+cameraInset+cameraBorder), 0),
						s.Background(func() s.Color { return canvasShellCard(ctx.Theme()) }), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: s.RGBA(0, 0, 0, .16)}))
					row := func(label, id, hint string, glyph *ui.SVG, enabled func() bool) {
						item := menu.Item().Label(label).Disabled(func() bool { return !enabled() }).
							Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Radius(6), s.Align(s.Center),
								s.Focused(s.Background(s.Palette.SurfaceHover))).
							OnClick(func() { run(id) })
						item.Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Box().Style(s.Width(14), s.Height(14)).Draw(func(p *ui.Painter, b ui.Rect) { p.Icon(glyph, b, s.Palette.TextMuted) })
								ui.Text(label).Style(s.FontSize(12), s.Grow(1))
								ui.Text(hint).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
							})
						})
					}
					if state.count > 0 {
						row("Fit View", "fit-all", "All", adaptiveFitIcon, canFit)
					}
					row("Reset Zoom", "reset-zoom", "100%", resetIcon, func() bool {
						if actions.CanvasResetReady != nil {
							return actions.CanvasResetReady()
						}
						return actions.CanvasCanReset
					})
				}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
			})
			if mode != string(workspaceToolbarEdit) {
				return
			}
			arrange := iconButton("Auto Layout", "auto-layout", adaptiveArrangeIcon, 28, 28, false).
				Disabled(!state.arrange || actions.CanvasAction == nil).
				OnClick(func() { run("auto-arrange-active") })
			canvasControlHint(arrange, "Auto Layout", canvasShortcut(actions, "auto-arrange-active"), false)
			switch {
			case state.count == 1:
				armed := pendingCanvasLink(state.tool)
				label, glyph := "Start link", linkIcon
				if armed {
					label, glyph = "Cancel link", cancelLinkIcon
				}
				link := iconButton(label, "start-link", glyph, 26, 26, true).Disabled(actions.CanvasLinkControl == nil || !armed && !state.connect).
					OnClick(func() {
						if actions.CanvasLinkControl != nil {
							actions.CanvasLinkControl()
						}
					})
				if actions.CanvasLinkFocus != nil && actions.CanvasLinkFocus(canvasLinkTriggerFocus) {
					link.AutoFocus()
				}
				if armed {
					canvasPendingLinkPopover(state.tool, state.anchorName, actions)
				}
			case state.reverse:
				iconButton("Reverse relationship", "reverse-link", adaptiveReverseIcon, 26, 26, true).
					OnClick(func() { run("reverse-relationship") })
			}
		})
	})
}

func canvasPendingLinkPopover(tool canvasConnectTool, anchor string, actions workspaceActions) {
	if actions.CanvasConnectAction == nil {
		return
	}
	if anchor == "" {
		anchor = "Selected"
	}
	diagram := []string{anchor, " → [next]"}
	if tool == connectCanvasSource {
		diagram = []string{"[next] → ", anchor}
	}
	ui.Column().Key("link-popover-c").Role(ui.RoleGroup).Label("Pending link").
		Style(s.Position(s.Absolute), s.Right(-6), s.Bottom(44), s.ZIndex(5), s.Width(168),
			s.Padding(8), s.Gap(6), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: s.RGBA(0, 0, 0, .17)})).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text("NEXT IMAGE").Style(s.FontSize(10), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Row().Style(s.MinWidth(0), s.Align(s.Center)).Children(func() {
					for _, part := range diagram {
						attrs := s.Of(s.FontSize(10), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true))
						if part == anchor {
							ui.Text(part).Style(attrs, s.MinWidth(0), s.Ellipsis("…"))
						} else {
							ui.Text(part).Style(attrs, s.NoShrink(true))
						}
					}
				})
			})
			ui.Box().Key("link-popover-caret").PassThrough(true).Style(s.Position(s.Absolute), s.Right(17), s.Bottom(-5),
				s.Width(10), s.Height(6)).Draw(func(p *ui.Painter, b ui.Rect) {
				var caret ui.Path
				caret.MoveTo(b.X, b.Y).LineTo(b.X+b.W/2, b.Y+b.H).LineTo(b.X+b.W, b.Y).Close()
				p.FillPath(&caret, s.Palette.Background)
			})
			ui.Row().Role(ui.RoleRadioGroup).Label("Next image role").
				Style(s.Padding(2), s.Gap(2), s.Radius(8), s.Background(s.Palette.SurfaceHover)).Children(func() {
				for _, option := range []struct {
					label string
					tool  canvasConnectTool
					focus canvasLinkFocusTarget
				}{{"Destination", connectCanvasDerivative, canvasLinkDestinationFocus}, {"Source", connectCanvasSource, canvasLinkSourceFocus}} {
					chosen := tool == option.tool
					radio := ui.ButtonBase().Key(option.label).Role(ui.RoleRadio).Label(option.label).Checked(chosen).
						Style(s.Width(72), s.NoShrink(true), s.Align(s.Center), s.Height(24), s.Padding(0, 4), s.Radius(5)).
						OnClick(func() { actions.CanvasConnectAction(option.tool) })
					if chosen {
						radio.Style(s.Background(s.Palette.Background))
					}
					radio.Children(func() {
						text := ui.Text(option.label).Style(s.FontSize(11), s.SingleLine(true), s.NoShrink(true))
						if chosen {
							text.Style(s.TextColor(s.Palette.Accent), s.FontWeight(600))
						}
					})
					if actions.CanvasLinkFocus != nil && actions.CanvasLinkFocus(option.focus) {
						radio.AutoFocus()
					}
				}
			})
		})
}
