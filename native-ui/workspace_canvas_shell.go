package nativeui

import (
	"math"
	"strings"

	"loom/internal/service"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type canvasDockState struct {
	count              int
	tool               canvasConnectTool
	connect, preview   bool
	fit, edit, arrange bool
}

func (d *Desktop) canvasDockStateOnUI() canvasDockState {
	connect := d.canEditCanvasRelationshipsOnUI(d.canvasPointerScopeOnUI())
	arrange := d.canArrangeOnUI() && d.paletteCanvasHasItems()
	state := canvasDockState{tool: d.currentCanvasConnectOnUI().tool, connect: connect, arrange: arrange}
	if !d.inspectorUsesAssetsSelectionOnUI() {
		state.count = len(d.selectedCanvasIDs)
		if d.selectedID != 0 {
			state.count++
		}
		state.preview = state.count == 1 && d.lightboxOpenActionOnUI() != nil
		state.fit = d.canvasHasFitSelectionOnUI() && d.canFitCanvasOnUI()
		state.edit = d.canvasSelectionGeometryReadyOnUI()
	}
	return state
}

func renderCanvasShell(data *WorkspaceData, selectedID int64, actions workspaceActions, errorText string, loading bool, theme *ui.Theme) {
	// TODO(mygo 1.0): .Background(canvasShellBackground(theme)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("canvas-shell").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvasShellBackground(theme)), s.Font("Segoe UI,Segoe UI Variable,system-ui")).Children(func() {
		drawers := canvasWorkspace(data, selectedID, actions, theme)
		if actions.RenderCanvasConnect != nil {
			if actions.CanvasFrame == nil {
				actions.RenderCanvasConnect()
			} else {
				ui.DynamicOn(func() canvasConnectTool { return actions.CanvasFrame().dock.tool }, func(canvasConnectTool) {
					actions.RenderCanvasConnect()
				})
			}
		}
		chrome := func(actions workspaceActions) {
			if actions.FocusCanvas {
				canvasFocusExit(actions.ToggleFocusCanvas, canvasShortcut(actions, "toggle-focus-canvas"), theme)
			} else {
				canvasTopPill(data, actions, theme)
				if actions.CanvasFrame == nil {
					canvasBottomDock(data.Mode, staticCanvasDockState(selectedID, actions), actions, theme)
				} else {
					ui.DynamicOn(func() canvasDockState { return actions.CanvasFrame().dock }, func(state canvasDockState) {
						canvasBottomDock(data.Mode, state, actions, theme)
					})
				}
			}
		}
		if actions.CanvasDrawerState == nil || actions.CanvasDrawerActions == nil {
			drawers()
			chrome(actions)
		} else {
			ui.DynamicOn(actions.CanvasDrawerState, func(state canvasDrawerView) {
				current := actions
				current.FocusCanvas = state.focus
				current.CanvasAssetsOpen = state.assets
				current.CanvasInspectorOpen = state.inspector
				current.Drawers = actions.CanvasDrawerActions()
				edges := actions.SelectedCanvasEdges
				if actions.CanvasFrame != nil {
					edges = actions.CanvasFrame().selectedEdges
				}
				renderCanvasDrawers(data, current, theme, edges)
				chrome(current)
			})
		}
		if actions.ReadShellNotice == nil {
			canvasShellNotice(actions, errorText, loading, theme)
		} else {
			ui.DynamicOn(actions.ReadShellNotice, func(notice desktopShellNotice) {
				current := actions
				current.CameraStatus, current.ArrangeStatus, current.ModeStatus = notice.camera, notice.arrange, notice.mode
				canvasShellNotice(current, notice.errorText, loading, theme)
			})
		}
		renderWorkspaceFocusNotice(actions, theme)
	})
}

func canvasTopPill(data *WorkspaceData, actions workspaceActions, theme *ui.Theme) {
	ui.Row().Key("canvas-top-overlay").Style(s.Position(s.Absolute), s.ZIndex(30), s.Left(12), s.Right(12), s.Top(12), s.Justify(s.Center)).PassThrough(true).Children(func() {
		canvasPill("Canvas workspace controls", theme, .95).Children(func() {
			toolbar := WorkspaceToolbarActions{
				ChangeMode: actions.ChangeMode, SelectRepository: actions.SelectRepository,
				RepoSwitcherOpen: actions.RepoSwitcherOpen, RepoSwitcherFocus: actions.RepoSwitcherFocus,
				RefreshRepoSwitcher: actions.RefreshRepoSwitcher, RepoWindowIsOpen: actions.RepoWindowIsOpen,
				ReadRepositories: actions.ReadRepositories, RepositoryMenuOpen: actions.RepositoryMenuOpen,
			}
			switchRepository(WorkspaceToolbarData{Repository: data.Repository, Repositories: actions.Repositories, Compact: true}, toolbar, theme)
			canvasModeSegment(normalizeCanvasMode(data.Mode), actions.ChangeMode, theme, actions.CanvasModeReady)
			button := canvasIconControl("Show commands", commandIcon, false, actions.OpenCommandPalette != nil, theme)
			canvasControlHint(button, "Show commands", canvasShortcut(actions, "show-commands"), true)
			if actions.CommandPaletteFocus != nil {
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				button.Ref(actions.CommandPaletteFocus)
			}
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			button.OnClick(func() {
				if actions.OpenCommandPalette != nil {
					actions.OpenCommandPalette()
				}
			})
			run := func(id string) {
				if actions.CanvasAction != nil {
					actions.CanvasAction(id)
				}
			}
			assets := canvasIconControl("Assets", panelLeftIcon, actions.CanvasAssetsOpen, actions.CanvasAction != nil, theme).
				Role(ui.RoleToggleButton).Checked(actions.CanvasAssetsOpen)
			canvasControlHint(assets, "Toggle Assets", canvasShortcut(actions, "toggle-assets"), true)
			assets.OnClick(func() {
				run("toggle-assets")
			})
			inspector := canvasIconControl("Inspector", panelRightIcon, actions.CanvasInspectorOpen, actions.CanvasAction != nil, theme).
				Role(ui.RoleToggleButton).Checked(actions.CanvasInspectorOpen)
			canvasControlHint(inspector, "Toggle Inspector", canvasShortcut(actions, "toggle-inspector"), true)
			inspector.OnClick(func() {
				run("toggle-inspector")
			})
			canvasIconControl("Repository actions", moreIcon, false,
				actions.OpenSettings != nil || actions.OpenPromptLibrary != nil || actions.ImportMedia != nil, theme).
				Tooltip("Repository actions").Ref(actions.RepositoryActionsFocus).PopoverMenuButton(func(menu *ui.Menu) {
				for _, item := range []struct {
					label string
					run   func()
				}{
					{"Settings…", actions.OpenSettings}, {"Prompt library…", actions.OpenPromptLibrary}, {"Import media", actions.ImportMedia},
				} {
					disabled := item.run == nil || item.label == "Import media" &&
						actions.ImportMediaAvailable != nil && !actions.ImportMediaAvailable()
					menu.Item(item.label).Disabled(disabled).OnClick(item.run)
				}
			})
		})
	})
}

func canvasModeSegment(mode string, change func(string), theme *ui.Theme, ready ...func() bool) {
	ui.Row().Key("canvas-mode").Role(ui.RoleGroup).Label("Canvas mode").Style(s.Gap(4)).Children(func() {
		for _, state := range []struct{ id, label string }{{"view", "View"}, {"edit", "Edit"}} {
			button := ui.ButtonBase().Key(state.id).Label(state.label).Role(ui.RoleToggleButton).Checked(mode == state.id).
				Disabled(func() bool {
					return change == nil || len(ready) > 0 && ready[0] != nil && !ready[0]()
				}).Style(s.Height(32), s.Padding(0, 12), s.Radius(4))
			textColor := theme.Text
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if mode == state.id {
				button.Style(s.Background(s.RGB(0, 103, 198)), s.Hover(s.Background(s.RGB(0, 91, 168))))
				textColor = s.RGB(255, 255, 255)
			} else {
				button.Style(s.Hover(s.Background(theme.Text.Alpha(.04))))
			}
			button.Children(func() {
				// TODO(mygo 1.0): .TextColor(textColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(textColor), s.SingleLine(true))
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			button.OnClick(func() {
				if change != nil {
					change(state.id)
				}
			})
		}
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
		preview: actions.OpenLightbox != nil, fit: actions.FitSelection != nil, edit: actions.EditCanvasSelection != nil,
		arrange: actions.Arrange != nil}
}

func canvasBottomDock(mode string, state canvasDockState, actions workspaceActions, theme *ui.Theme) {
	ui.Row().Key("canvas-dock-overlay").Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(16), s.Justify(s.Center)).PassThrough(true).Children(func() {
		canvasPill("Canvas Actions", theme, .90).Children(func() {
			command := func(label, id string, icon *ui.SVG, enabled bool) ui.Element {
				control := canvasIconControl(label, icon, false, enabled && actions.CanvasAction != nil, theme).Style(s.Width(32), s.Height(32))
				canvasControlHint(control, label, canvasShortcut(actions, id), false)
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				control.OnClick(func() {
					if actions.CanvasAction != nil {
						actions.CanvasAction(id)
					}
				})
				return control
			}
			connect := func(label string, icon *ui.SVG, tool canvasConnectTool) {
				control := canvasIconControl(label, icon, state.tool == tool, actions.CanvasConnectAction != nil, theme).Style(s.Width(32), s.Height(32))
				var key ui.Key
				switch tool {
				case connectCanvasDerivative:
					key = ui.KeyD
				case connectCanvasSource:
					key = ui.KeyS
				case connectCanvasReverse:
					key = ui.KeyR
				}
				canvasControlHint(control, label, shortcutChord{key: key}, false)
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				control.OnClick(func() {
					if actions.CanvasConnectAction != nil {
						actions.CanvasConnectAction(tool)
					}
				})
			}
			switch state.count {
			case 0:
				fit := command("Fit all", "fit-all", fitIcon, actions.Fit != nil || actions.CanvasFitReady != nil)
				if actions.CanvasFitReady != nil {
					fit.Disabled(func() bool { return actions.CanvasAction == nil || !actions.CanvasFitReady() })
				}
				command("Fit selection", "fit-selection", focusIcon, false)
				reset := command("Reset 100%", "reset-zoom", resetIcon, actions.CanvasCanReset || actions.CanvasResetReady != nil)
				if actions.CanvasResetReady != nil {
					reset.Disabled(func() bool { return actions.CanvasAction == nil || !actions.CanvasResetReady() })
				}
			case 1:
				if state.connect {
					connect("Connect derivative", linkIcon, connectCanvasDerivative)
					connect("Connect source", linkIcon, connectCanvasSource)
				}
				command("Preview", "preview-selection", eyeIcon, state.preview)
				command("Locate", "locate-selection", locateIcon, state.count == 1)
				command("Inspect", "open-inspector", panelRightIcon, state.count == 1)
				command("Fit selection", "fit-selection", focusIcon, state.fit)
			}
			if state.connect {
				connect("Reverse relationship", reverseIcon, connectCanvasReverse)
			}
			if state.count > 1 {
				command("Align Horizontally", alignCanvasHorizontal, alignHorizontalIcon, state.edit)
				command("Align Vertically", alignCanvasVertical, alignVerticalIcon, state.edit)
				command("Arrange Subgraph", arrangeCanvasSelected, arrangeIcon, state.edit)
			}
			command("Auto-arrange", "auto-arrange-active", arrangeIcon, mode != string(workspaceToolbarView) && state.arrange)
		})
	})
}

func canvasPill(label string, theme *ui.Theme, opacity float32) ui.Element {
	// TODO(mygo 1.0): .Border(theme.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(canvasShellCard(theme).Alpha(opacity)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Key(label).Role(ui.RoleToolbar).Label(label).Style(s.Align(s.Center), s.Gap(4), s.Padding(6), s.Radius(24), s.BorderWidth(1), s.BorderColor(theme.Border), s.Background(canvasShellCard(theme).Alpha(opacity)), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 16, Spread: 0, Color: s.RGBA(0, 0, 0, .16)}))
}

func canvasIconControl(label string, icon *ui.SVG, pressed, enabled bool, theme *ui.Theme) ui.Element {
	button := ui.ButtonBase().Key(label).Label(label).Style(s.Width(36), s.Height(36), s.Radius(18)).Disabled(!enabled)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if pressed {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Style(s.Background(canvasPrimarySoft(theme)))
	} else {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Style(s.Hover(s.Background(theme.SurfaceHover)))
	}
	hover := ui.NewSignal(false)
	return button.OnHover(hover.Set).Draw(func(p *ui.Painter, bounds ui.Rect) {
		ink := theme.Text
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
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
	theme := ui.Current().Theme()
	description := label
	if shortcut.key != ui.KeyUnknown {
		button.KeyShortcuts(shortcut.mods, shortcut.key)
		description += " · " + displayShortcutText(shortcut.label())
	}
	// TooltipBase places tips above the anchor and flips at window edges.
	// Keep the Canvas chrome's "below" intent available for a configurable tip.
	ui.TooltipBase(button, description, func(tip ui.Element) {
		tip.Style(s.Padding(6, 10), s.Gap(8), s.Align(s.Center), s.Radius(6),
			s.Background(canvasShellCard(theme)), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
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

func canvasFocusExit(toggle func(), shortcut shortcutChord, theme *ui.Theme) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	height := c.Size().Get().Height
	// TODO(mygo 1.0): .Top(max(0, height/2-24)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(canvasShellCard(theme).Alpha(.70)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(theme.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	exit := ui.ButtonBase().Key("exit-focus-canvas").Style(s.Position(s.Absolute), s.ZIndex(40), s.Left(0), s.Top(max(0, height/2-24)), s.Height(48), s.Width(8), s.Opacity(.55), s.Background(canvasShellCard(theme).Alpha(.70)), s.BorderWidth(1), s.BorderColor(theme.Border), s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, .14)}), s.Radius(0, 24, 24, 0)).Label("Exit Focus Canvas").
		Disabled(toggle == nil)
	canvasControlHint(exit, "Exit Focus Canvas", shortcut, false)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	hover, focused := ui.NewSignal(false), ui.NewSignal(false)
	expanded := func() bool { return hover.Get() || focused.Get() }
	expandedLook := []s.Attr{s.Width(192), s.Opacity(1), s.Background(canvasShellCard(theme).Alpha(.90))}
	exit.OnHover(hover.Set).OnFocus(focused.Set).
		Style(s.Hover(expandedLook...), s.Focused(expandedLook...), s.Overflow(s.Clip)).Children(func() {
		ui.Show(expanded, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(0, 8)).Children(func() {
				ui.Icon(panelRightIcon).Style(s.Width(16), s.Height(16))
				ui.Text("Exit Focus Canvas").Style(s.FontSize(12), s.FontWeight(550), s.SingleLine(true))
			})
		})
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	exit.OnClick(func() {
		if toggle != nil {
			toggle()
		}
	})
}

func canvasShellNotice(actions workspaceActions, errorText string, loading bool, theme *ui.Theme) {
	var messages []string
	if errorText != "" {
		messages = append(messages, errorText)
	}
	if actions.ModeStatus != "" && (strings.Contains(actions.ModeStatus, "failed") || actions.ReconciliationRequired) {
		messages = append(messages, actions.ModeStatus)
	}
	if strings.HasPrefix(actions.CameraStatus, "Camera not saved:") {
		messages = append(messages, actions.CameraStatus)
	}
	if strings.Contains(actions.ArrangeStatus, "failed") {
		messages = append(messages, actions.ArrangeStatus)
	}
	message := strings.Join(messages, "\n")
	role, border := ui.RoleAlert, theme.Danger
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
		role, border = ui.RoleStatus, theme.Border
	}
	if message == "" && !actions.ReconciliationRequired {
		return
	}
	hidden := ui.NewSignal(false)
	ui.Show(func() bool { return !hidden.Get() }, func() {
		ui.Row().Key("canvas-notice").Style(s.Position(s.Absolute), s.ZIndex(31), s.Left(12), s.Right(12), s.Top(64), s.Justify(s.Center)).PassThrough(true).Children(func() {
			// TODO(mygo 1.0): .Background(canvasShellCard(theme)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.MaxWidth(620), s.Align(s.Center), s.Gap(12), s.Padding(8, 12), s.Radius(6), s.Background(canvasShellCard(theme)), s.BorderWidth(1), s.BorderColor(border)).Role(role).Children(func() {
				ui.Text(message).Style(s.Shrink(1))
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if actions.ReconciliationRequired {
					ui.Button("Reload canvas").Disabled(actions.ReloadCanvas == nil).OnClick(func() {
						if actions.ReloadCanvas != nil {
							actions.ReloadCanvas()
						}
					})
				}
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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

func canvasEmptyCard(hasAssets bool, theme *ui.Theme) {
	hint := "Import media or drop files onto the canvas."
	if hasAssets {
		hint = "Drag an asset from Assets onto the canvas."
	}
	ui.Column().Key("canvas-empty-overlay").Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(32), s.Right(32), s.Justify(s.Center), s.Align(s.Center)).PassThrough(true).
		Children(func() {
			// TODO(mygo 1.0): .Background(theme.Surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(theme.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key("canvas-empty-card").PassThrough(true).Style(s.Width(s.Fill), s.MaxWidth(384), s.Padding(20), s.Radius(12), s.Background(theme.Surface), s.BorderWidth(1), s.BorderColor(theme.Border)).Children(func() {
				ui.Text("Start with an asset").Role(ui.RoleHeading).Style(s.FontSize(14), s.FontWeight(600))
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(hint).Style(s.Margin(4, 0, 0, 0), s.FontSize(12), s.TextColor(theme.TextMuted))
				// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Ctrl/Cmd-drag image → image to create a relationship.").Style(s.Margin(16, 0, 0, 0), s.FontSize(12), s.TextColor(theme.TextMuted))
			})
		})
}
