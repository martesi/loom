package nativeui

import (
	"math"
	"strings"
	"time"

	"loom/internal/service"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type canvasDockState struct {
	anchorName                     string
	count                          int
	tool                           canvasConnectTool
	connect, fit, arrange, reverse bool
}

func (d *Desktop) canvasDockStateOnUI() canvasDockState {
	// Modal input guards must not replace the dock that opened Lightbox.
	// Keep its controls mounted so DialogBase can restore the opener.
	if d.lightbox != nil && d.lightbox.repository == d.workspace {
		return d.lightbox.canvasDock
	}
	connect := d.canEditCanvasRelationshipsOnUI(d.canvasPointerScopeOnUI())
	arrange := d.canArrangeOnUI() && d.paletteCanvasHasItems()
	pending := d.currentCanvasConnectOnUI()
	state := canvasDockState{tool: pending.tool, anchorName: pending.anchorName, connect: connect, arrange: arrange}
	if !d.inspectorUsesAssetsSelectionOnUI() {
		state.count = len(d.selectedCanvasIDs)
		if d.selectedID != 0 {
			state.count++
		}
		state.fit = d.canvasHasFitSelectionOnUI() && d.canNavigateCanvasCameraOnUI()
		state.reverse = state.count == 0 && d.canvasEdgeEditActionOnUI() != nil
	}
	return state
}

func renderCanvasShell(data *WorkspaceData, selectedID int64, actions workspaceActions, errorText string, loading bool) {
	c := ui.Current()
	ui.Column().Key("canvas-shell").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return canvasShellBackground(c.Theme()) }), s.Font("Segoe UI,Segoe UI Variable,system-ui")).Children(func() {
		drawers := canvasWorkspace(data, selectedID, actions)
		chrome := func(actions workspaceActions) {
			if actions.RenderCanvasConnect != nil {
				if actions.CanvasFrame == nil {
					actions.RenderCanvasConnect()
				} else {
					ui.DynamicOn(func() canvasConnectTool { return actions.CanvasFrame().dock.tool }, func(canvasConnectTool) {
						actions.RenderCanvasConnect()
					})
				}
			}
			if actions.FocusCanvas {
				canvasFocusExit(actions.ToggleFocusCanvas, canvasShortcut(actions, "toggle-focus-canvas"))
			} else {
				canvasTopPill(data, actions)
				if actions.CanvasFrame == nil {
					canvasBottomDock(data.Mode, staticCanvasDockState(selectedID, actions), actions)
				} else {
					ui.DynamicOn(func() canvasDockState { return actions.CanvasFrame().dock }, func(state canvasDockState) {
						canvasBottomDock(data.Mode, state, actions)
					})
				}
			}
		}
		if actions.CanvasDrawerState == nil || actions.CanvasDrawerActions == nil {
			if !actions.FocusCanvas && actions.Drawers.renderTrigger != nil {
				actions.Drawers.renderTrigger(func() bool { return actions.CanvasAssetsOpen })
			}
			drawers()
			chrome(actions)
		} else {
			if trigger := actions.Drawers.renderTrigger; trigger != nil {
				ui.Show(func() bool { return !actions.CanvasDrawerState().focus }, func() { trigger(func() bool { return actions.CanvasDrawerState().assets }) })
			}
			ui.DynamicOn(actions.CanvasDrawerState, func(state canvasDrawerView) {
				current := actions
				current.FocusCanvas = state.focus
				current.CanvasAssetsOpen = state.assets
				current.CanvasInspectorOpen = state.inspector
				current.Drawers = actions.CanvasDrawerActions()
				// The retained inspector owns its live relationship selection.
				renderCanvasDrawers(data, current, nil)
				chrome(current)
			})
		}
		if actions.ReadShellNotice == nil {
			canvasShellNotice(actions, errorText, loading)
		} else {
			ui.DynamicOn(actions.ReadShellNotice, func(notice desktopShellNotice) {
				current := actions
				current.CameraStatus, current.ArrangeStatus, current.ModeStatus = notice.camera, notice.arrange, notice.mode
				canvasShellNotice(current, notice.errorText, loading)
			})
		}
		renderWorkspaceFocusNotice(actions)
	})
}

func canvasTopPill(data *WorkspaceData, actions workspaceActions) {
	top := float32(12)
	if !extendedWorkspace {
		top = 14
	}
	ui.Row().Key("canvas-top-overlay").Style(s.Position(s.Absolute), s.ZIndex(30), s.Left(12), s.Right(12), s.Top(top), s.Justify(s.Center)).PassThrough(true).Children(func() {
		pill := canvasPill("Canvas workspace controls", .95)
		if !extendedWorkspace {
			pill.Style(s.Padding(4, 8), s.Gap(6))
		}
		pill.Children(func() {
			canvasModeSegment(normalizeCanvasMode(data.Mode), actions.ModePendingTarget, actions.ChangeMode, actions.CanvasModeReady, actions.ModeIndicatorVisible)
			if extendedWorkspace {
				button := canvasIconControl("Show commands", commandIcon, false, actions.OpenCommandPalette != nil)
				canvasControlHint(button, "Show commands", canvasShortcut(actions, "show-commands"), true)
				if actions.CommandPaletteFocus != nil {
					button.Ref(actions.CommandPaletteFocus)
				}
				button.OnClick(func() {
					if actions.OpenCommandPalette != nil {
						actions.OpenCommandPalette()
					}
				})
			}
			run := func(id string) {
				if actions.CanvasAction != nil {
					actions.CanvasAction(id)
				}
			}
			if actions.Drawers.renderFloating == nil {
				assets := canvasIconControl("Assets", panelLeftIcon, actions.CanvasAssetsOpen, actions.CanvasAction != nil).
					Role(ui.RoleToggleButton).Checked(actions.CanvasAssetsOpen)
				canvasControlHint(assets, "Toggle Assets", canvasShortcut(actions, "toggle-assets"), true)
				assets.OnClick(func() {
					run("toggle-assets")
				})
			}
			if extendedWorkspace {
				inspector := canvasIconControl("Inspector", panelRightIcon, actions.CanvasInspectorOpen, actions.CanvasAction != nil).
					Role(ui.RoleToggleButton).Checked(actions.CanvasInspectorOpen)
				canvasControlHint(inspector, "Toggle Inspector", canvasShortcut(actions, "toggle-inspector"), true)
				inspector.OnClick(func() {
					run("toggle-inspector")
				})
			}
			if !extendedWorkspace {
				ui.Box().Style(s.Width(1), s.Height(16), s.Margin(0, 2), s.Background(s.Palette.Border)).AccessHidden(true)
			}
			repositoryFileMenu(data, actions)
		})
	})
}

const canvasPillRadius = 24

const canvasModeIndicatorDelay = 150 * time.Millisecond

var (
	canvasModeSpinnerTrack = lightboxIcon(`<circle cx="12" cy="12" r="9" stroke-width="3"/>`)
	canvasModeSpinnerArc   = lightboxIcon(`<path d="M12 3a9 9 0 0 1 9 9" stroke-width="3"/>`)
)

func canvasModeSegment(mode, pending string, change func(string), ready, visible func() bool) {
	c := ui.Current()
	if visible == nil {
		visible = func() bool { return false }
	}
	height := float32(32)
	if !extendedWorkspace {
		height = 27
	}
	ui.Row().Key("canvas-mode").Role(ui.RoleGroup).Label("Canvas mode").Style(s.Gap(4)).Children(func() {
		for _, state := range []struct{ id, label string }{{"view", "View"}, {"edit", "Edit"}} {
			ui.Box().Key(state.id).Children(func() {
				button := ui.ButtonBase().Label(state.label).Role(ui.RoleToggleButton).Checked(mode == state.id).
					Disabled(func() bool {
						return pending != "" || change == nil || ready != nil && !ready()
					}).Style(s.Height(height), s.Padding(0, 12), s.Radius(canvasPillRadius))
				if state.id == pending {
					button.Busy(true).Style(s.Disabled(s.Opacity(.85)), s.PaddingLeft(func() float32 {
						if visible() {
							return 28
						}
						return 12
					}))
				}
				textColor := s.Palette.Text
				if mode == state.id {
					button.Style(s.Background(s.RGB(0, 103, 198)), s.Hover(s.Background(s.RGB(0, 91, 168))))
					textColor = s.RGB(255, 255, 255)
					if pending != "" {
						button.Style(s.Disabled(s.Opacity(1)))
					}
				} else {
					button.Style(s.Hover(s.Background(s.Palette.Text.Alpha(.04))))
				}
				button.Children(func() {
					ui.Text(state.label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(textColor), s.SingleLine(true))
				})
				button.OnClick(func() {
					if pending == "" && change != nil {
						change(state.id)
					}
				})
				if state.id == pending {
					ui.Show(visible, func() { canvasModeIndicator(c, state.label, height) })
				}
			})
		}
	})
}

// The pending target announces separately so the delayed artwork is silent.
func canvasModeIndicator(c *ui.Context, label string, height float32) {
	ui.Box().IgnoreInput(true).Role(ui.RoleStatus).Label("Switching to "+label).
		Style(s.Position(s.Absolute), s.Left(12), s.Top((height-12)/2), s.Width(12), s.Height(12)).
		Draw(func(p *ui.Painter, bounds ui.Rect) {
			center := bounds.Center()
			if p.ReduceMotion() {
				p.Fill(ui.Rect{X: center.X - 4, Y: center.Y - 4, W: 8, H: 8}, s.RGB(0, 102, 204), 4)
				return
			}
			color := c.Theme().TextMuted
			p.Icon(canvasModeSpinnerTrack, bounds, color.Alpha(.25))
			const turn = 900
			degrees := float32(p.Now().UnixMilli()%turn) * (360.0 / turn)
			p.Transform(ui.Rotation(degrees).Around(center.X, center.Y), func() {
				p.Icon(canvasModeSpinnerArc, bounds, color)
			})
			p.RepaintAfter(32 * time.Millisecond)
		})
}

func staticCanvasDockState(selectedID int64, actions workspaceActions) canvasDockState {
	count := len(actions.SelectedCanvasIDs)
	if selectedID != 0 {
		count++
	}
	if actions.AssetsOwnSelection {
		count = 0
	}
	return canvasDockState{count: count, tool: actions.CanvasConnect, connect: actions.CanvasCanConnect,
		fit: actions.FitSelection != nil, arrange: actions.Arrange != nil,
		reverse: count == 0 && !actions.AssetsOwnSelection && actions.CanvasCanConnect && len(actions.SelectedCanvasEdges) == 1}
}

func canvasPill(label string, opacity float32) ui.Element {
	c := ui.Current()
	return ui.Row().Key(label).Role(ui.RoleToolbar).Label(label).Style(s.Align(s.Center), s.Gap(4), s.Padding(6), s.Radius(canvasPillRadius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(func() s.Color { return canvasShellCard(c.Theme()).Alpha(opacity) }), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: s.RGBA(0, 0, 0, .16)}))
}

func canvasIconControl(label string, icon *ui.SVG, pressed, enabled bool) ui.Element {
	c := ui.Current()
	button := ui.ButtonBase().Key(label).Label(label).Style(s.Width(36), s.Height(36), s.Radius(18)).Disabled(!enabled)
	if pressed {
		button.Style(s.Background(func() s.Color { return canvasPrimarySoft(c.Theme()) }))
	} else {
		button.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	hover := ui.NewSignal(false)
	return button.OnHover(hover.Set).Draw(func(p *ui.Painter, bounds ui.Rect) {
		ink := s.Palette.Text
		if !enabled {
			ink = ink.Alpha(.4)
		} else if !pressed && !hover.Peek() && !button.Focused() {
			ink = ink.Alpha(.75)
		}
		side := min(16, bounds.W-18)
		p.Icon(icon, ui.Rect{X: bounds.X + (bounds.W-side)/2, Y: bounds.Y + (bounds.H-side)/2, W: side, H: side}, ink)
	})
}

func canvasPrimarySoft(theme *ui.Theme) s.Color {
	if theme.Dark {
		return s.RGBA(0, 103, 198, .15)
	}
	return s.RGB(234, 243, 252)
}

func canvasShortcut(actions workspaceActions, id string) shortcutChord {
	if actions.CanvasShortcut == nil {
		return shortcutChord{}
	}
	return actions.CanvasShortcut(id)
}

func canvasControlHint(button ui.Element, label string, shortcut shortcutChord, below bool) {
	c := ui.Current()
	description := label
	if shortcut.key != ui.KeyUnknown {
		button.KeyShortcuts(shortcut.mods, shortcut.key)
		description += " · " + displayShortcutText(shortcut.label())
	}
	// TooltipBase places tips above the anchor and flips at window edges.
	// Keep the Canvas chrome's "below" intent available for a configurable tip.
	ui.TooltipBase(button, description, func(tip ui.Element) {
		tip.Style(s.Padding(6, 10), s.Gap(8), s.Align(s.Center), s.Radius(6),
			s.Background(func() s.Color { return canvasShellCard(c.Theme()) }), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: s.RGBA(0, 0, 0, .16)})).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(550))
				if shortcut.key != ui.KeyUnknown {
					shortcutKeycaps(shortcut.label())
				}
			})
		})
	})
}

func canvasFocusExit(toggle func(), shortcut shortcutChord) {
	c := ui.Current()
	exit := ui.ButtonBase().Key("exit-focus-canvas").Style(s.Position(s.Absolute), s.ZIndex(40), s.Left(0), s.Top(func() float32 { return max(0, c.Size().Get().Height/2-24) }), s.Height(48), s.Width(8), s.Opacity(.55), s.Background(s.Palette.Background.Alpha(.70)), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, .14)}), s.Radius(0, 24, 24, 0)).Label("Exit Focus Canvas").
		Disabled(toggle == nil)
	canvasControlHint(exit, "Exit Focus Canvas", shortcut, false)
	hover, focused := ui.NewSignal(false), ui.NewSignal(false)
	expanded := func() bool { return hover.Get() || focused.Get() }
	expandedLook := []s.Attr{s.Width(192), s.Opacity(1), s.Background(s.Palette.Background.Alpha(.90))}
	exit.OnHover(hover.Set).OnFocus(focused.Set).
		Style(s.Hover(expandedLook...), s.Focused(expandedLook...), s.Overflow(s.Clip)).Children(func() {
		ui.Show(expanded, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(0, 8)).Children(func() {
				ui.Icon(panelRightIcon).Style(s.Width(16), s.Height(16))
				ui.Text("Exit Focus Canvas").Style(s.FontSize(12), s.FontWeight(550), s.SingleLine(true))
			})
		})
	})
	exit.OnClick(func() {
		if toggle != nil {
			toggle()
		}
	})
}

func canvasShellNotice(actions workspaceActions, errorText string, loading bool) {
	var messages []string
	if errorText != "" {
		messages = append(messages, errorText)
	}
	if actions.ModeStatus != "" && actions.ReconciliationRequired {
		messages = append(messages, actions.ModeStatus)
	}
	if strings.HasPrefix(actions.CameraStatus, "Camera not saved:") {
		messages = append(messages, actions.CameraStatus)
	}
	if strings.Contains(actions.ArrangeStatus, "failed") {
		messages = append(messages, actions.ArrangeStatus)
	}
	message := strings.Join(messages, "\n")
	role, border := ui.RoleAlert, s.Palette.Danger
	dismissed := actions.CanvasDismissedNotice
	if dismissed != nil && *dismissed != message {
		*dismissed = ""
	}
	canDismiss := message != "" && dismissed != nil && !actions.ReconciliationRequired
	if canDismiss && *dismissed == message {
		return
	}
	if message == "" && loading {
		message = "Loading repository data…"
		role, border = ui.RoleStatus, s.Palette.Border
	}
	if message == "" && !actions.ReconciliationRequired {
		return
	}
	hidden := ui.NewSignal(false)
	ui.Show(func() bool { return !hidden.Get() }, func() {
		ui.Row().Key("canvas-notice").Style(s.Position(s.Absolute), s.ZIndex(31), s.Left(12), s.Right(12), s.Top(64), s.Justify(s.Center)).PassThrough(true).Children(func() {
			ui.Row().Style(s.MaxWidth(620), s.Align(s.Center), s.Gap(12), s.Padding(8, 12), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(border)).Role(role).Children(func() {
				ui.Text(message).Style(s.Shrink(1))
				if actions.ReconciliationRequired {
					ui.Button("Reload canvas").Disabled(actions.ReloadCanvas == nil).OnClick(func() {
						if actions.ReloadCanvas != nil {
							actions.ReloadCanvas()
						}
					})
				}
				if canDismiss {
					ui.Button("Dismiss").OnClick(func() {
						*dismissed = message
						hidden.Set(true)
					})
				}
			})
		})
	})
}

func canvasShellBackground(theme *ui.Theme) s.Color {
	if theme.Dark {
		return s.RGB(15, 15, 17)
	}
	return s.RGB(249, 249, 248)
}

func canvasShellCard(theme *ui.Theme) s.Color {
	if theme.Dark {
		return s.RGB(24, 24, 27)
	}
	return s.RGB(255, 255, 255)
}

func drawCanvasPaper(p *ui.Painter, bounds ui.Rect, viewport service.Viewport, dark bool) {
	step := float32(20 * viewport.Zoom)
	if !validViewport(viewport) || step <= 0 || bounds.W*bounds.H/(step*step) > 4600 {
		// Subpixel Wails dots fade into the paper near minimum zoom. Cap the
		// paint work rather than submitting tens of thousands of tiny shapes.
		return
	}
	dot := float32(viewport.Zoom)
	start := func(translation float64) float32 {
		return float32(math.Mod(translation+float64(step)*1.5, float64(step)))
	}
	color := s.RGB(171, 171, 177)
	if dark {
		color = s.RGB(77, 77, 82)
	}
	for y := start(viewport.Y); y < bounds.H; y += step {
		for x := start(viewport.X); x < bounds.W; x += step {
			p.Fill(ui.Rect{X: bounds.X + x, Y: bounds.Y + y, W: dot, H: dot}, color, dot/2)
		}
	}
}

func canvasEmptyCard(hasAssets bool) {
	hint := "Import media or drop files onto the canvas."
	if hasAssets {
		hint = "Drag an asset from Assets onto the canvas."
	}
	ui.Column().Key("canvas-empty-overlay").Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(32), s.Right(32), s.Justify(s.Center), s.Align(s.Center)).PassThrough(true).
		Children(func() {
			ui.Column().Key("canvas-empty-card").PassThrough(true).Style(s.Width(s.Fill), s.MaxWidth(384), s.Padding(20), s.Radius(12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Text("Start with an asset").Role(ui.RoleHeading).Style(s.FontSize(14), s.FontWeight(600))
				ui.Text(hint).Style(s.Margin(4, 0, 0, 0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("Ctrl/Cmd-drag image → image to create a relationship.").Style(s.Margin(16, 0, 0, 0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		})
}
