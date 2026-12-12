package nativeui

import (
	"math"
	"strings"

	"loom/internal/service"

	"github.com/egoist/mygo/ui"
)

func renderCanvasShell(c *ui.Context, data *WorkspaceData, selectedID int64, actions workspaceActions, errorText string, loading bool, theme *ui.Theme) {
	ui.Column(c.Key("canvas-shell")).Fill().Background(canvasShellBackground(theme)).Font("Segoe UI,Segoe UI Variable,system-ui").Children(func() {
		drawers := canvasWorkspace(c, data, selectedID, actions, theme)
		drawers()
		if actions.RenderCanvasConnect != nil {
			actions.RenderCanvasConnect(c)
		}
		if actions.FocusCanvas {
			canvasFocusExit(c, actions.ToggleFocusCanvas, canvasShortcut(actions, "toggle-focus-canvas"), theme)
		} else {
			canvasTopPill(c, data, actions, theme)
			canvasBottomDock(c, data.Mode, selectedID, actions, theme)
		}
		canvasShellNotice(c, actions, errorText, loading, theme)
		renderRepositoryFocusNotice(c, actions.WindowFocusNotice, theme)
	})
}

func canvasTopPill(c *ui.Context, data *WorkspaceData, actions workspaceActions, theme *ui.Theme) {
	ui.Row(c.Key("canvas-top-overlay")).Absolute().ZIndex(30).PassThrough().Left(12).Right(12).Top(12).Justify(ui.Center).Children(func() {
		canvasPill(c, "Canvas workspace controls", theme, .95).Children(func() {
			toolbar := WorkspaceToolbarActions{
				ChangeMode: actions.ChangeMode, SelectRepository: actions.SelectRepository,
				RepoSwitcherOpen: actions.RepoSwitcherOpen, RepoSwitcherFocus: actions.RepoSwitcherFocus,
				RefreshRepoSwitcher: actions.RefreshRepoSwitcher, RepoWindowIsOpen: actions.RepoWindowIsOpen,
			}
			switchRepository(c, WorkspaceToolbarData{Repository: data.Repository, Repositories: actions.Repositories, Compact: true}, toolbar, theme)
			canvasModeSegment(c, normalizeCanvasMode(data.Mode), actions.ChangeMode, theme)
			button := canvasIconControl(c, "Show commands", commandIcon, false, actions.OpenCommandPalette != nil, theme)
			canvasControlHint(c, button, "Show commands", canvasShortcut(actions, "show-commands"), true)
			if actions.CommandPaletteFocus != nil {
				button.Bind(actions.CommandPaletteFocus)
			}
			if button.Clicked() && actions.OpenCommandPalette != nil {
				actions.OpenCommandPalette()
			}
			run := func(id string) {
				if actions.CanvasAction != nil {
					actions.CanvasAction(id)
				}
			}
			assets := canvasIconControl(c, "Assets", panelLeftIcon, actions.CanvasAssetsOpen, actions.CanvasAction != nil, theme).
				Role(ui.RoleToggleButton).Checked(actions.CanvasAssetsOpen)
			canvasControlHint(c, assets, "Toggle Assets", canvasShortcut(actions, "toggle-assets"), true)
			if assets.Clicked() {
				run("toggle-assets")
			}
			inspector := canvasIconControl(c, "Inspector", panelRightIcon, actions.CanvasInspectorOpen, actions.CanvasAction != nil, theme).
				Role(ui.RoleToggleButton).Checked(actions.CanvasInspectorOpen)
			canvasControlHint(c, inspector, "Toggle Inspector", canvasShortcut(actions, "toggle-inspector"), true)
			if inspector.Clicked() {
				run("toggle-inspector")
			}
			canvasIconControl(c, "Repository actions", moreIcon, false,
				actions.OpenSettings != nil || actions.OpenPromptLibrary != nil || actions.ImportMedia != nil, theme).
				Tooltip("Repository actions").Bind(actions.RepositoryActionsFocus).PopoverMenuButton(func(menu *ui.Menu) {
				for _, item := range []struct {
					label string
					run   func()
				}{
					{"Settings…", actions.OpenSettings}, {"Prompt library…", actions.OpenPromptLibrary}, {"Import media", actions.ImportMedia},
				} {
					if menu.Item(item.label).Disabled(item.run == nil).Chosen() && item.run != nil {
						item.run()
					}
				}
			})
		})
	})
}

func canvasModeSegment(c *ui.Context, mode string, change func(string), theme *ui.Theme) {
	ui.Row(c.Key("canvas-mode")).Role(ui.RoleGroup).Label("Canvas mode").Gap(4).Children(func() {
		for _, state := range []struct{ id, label string }{{"view", "View"}, {"edit", "Edit"}} {
			button := ui.ButtonBase(c.Key(state.id)).Label(state.label).Role(ui.RoleToggleButton).Checked(mode == state.id).
				Disabled(change == nil).Height(32).Padding(0, 12).Radius(4)
			textColor := theme.Text
			if mode == state.id {
				background := ui.RGB(0, 103, 198)
				if button.Hovered() && change != nil {
					background = ui.RGB(0, 91, 168)
				}
				button.Background(background)
				textColor = ui.RGB(255, 255, 255)
			} else if button.Hovered() && change != nil {
				button.Background(theme.Text.Alpha(.04))
			}
			button.Children(func() { ui.Text(c, state.label).FontSize(12).FontWeight(600).TextColor(textColor).SingleLine() })
			if button.Clicked() && change != nil {
				change(state.id)
			}
		}
	})
}

func canvasBottomDock(c *ui.Context, mode string, selectedID int64, actions workspaceActions, theme *ui.Theme) {
	selection := len(actions.SelectedCanvasIDs)
	if selectedID != 0 {
		selection++
	}
	if actions.AssetsOwnSelection {
		selection = 0
	}
	ui.Row(c.Key("canvas-dock-overlay")).Absolute().PassThrough().Left(12).Right(12).Bottom(16).Justify(ui.Center).Children(func() {
		canvasPill(c, "Canvas Actions", theme, .90).Children(func() {
			command := func(label, id string, icon *ui.SVG, enabled bool) {
				control := canvasIconControl(c, label, icon, false, enabled && actions.CanvasAction != nil, theme).Size(32, 32)
				canvasControlHint(c, control, label, canvasShortcut(actions, id), false)
				if control.Clicked() && actions.CanvasAction != nil {
					actions.CanvasAction(id)
				}
			}
			connect := func(label string, icon *ui.SVG, tool canvasConnectTool) {
				control := canvasIconControl(c, label, icon, actions.CanvasConnect == tool, actions.CanvasConnectAction != nil, theme).Size(32, 32)
				var key ui.Key
				switch tool {
				case connectCanvasDerivative:
					key = ui.KeyD
				case connectCanvasSource:
					key = ui.KeyS
				case connectCanvasReverse:
					key = ui.KeyR
				}
				canvasControlHint(c, control, label, shortcutChord{key: key}, false)
				if control.Clicked() && actions.CanvasConnectAction != nil {
					actions.CanvasConnectAction(tool)
				}
			}
			switch selection {
			case 0:
				command("Fit all", "fit-all", fitIcon, actions.Fit != nil)
				command("Fit selection", "fit-selection", focusIcon, false)
				command("Reset 100%", "reset-zoom", resetIcon, actions.CanvasCanReset)
			case 1:
				if actions.CanvasCanConnect {
					connect("Connect derivative", linkIcon, connectCanvasDerivative)
					connect("Connect source", linkIcon, connectCanvasSource)
				}
				command("Preview", "preview-selection", eyeIcon, actions.OpenLightbox != nil)
				command("Locate", "locate-selection", locateIcon, selectedID > 0)
				command("Inspect", "open-inspector", panelRightIcon, selectedID > 0)
				command("Fit selection", "fit-selection", focusIcon, actions.FitSelection != nil)
			}
			if actions.CanvasCanConnect {
				connect("Reverse relationship", reverseIcon, connectCanvasReverse)
			}
			if selection > 1 {
				command("Align Horizontally", alignCanvasHorizontal, alignHorizontalIcon, actions.EditCanvasSelection != nil)
				command("Align Vertically", alignCanvasVertical, alignVerticalIcon, actions.EditCanvasSelection != nil)
				command("Arrange Subgraph", arrangeCanvasSelected, arrangeIcon, actions.EditCanvasSelection != nil)
			}
			command("Auto-arrange", "auto-arrange-active", arrangeIcon, mode != string(workspaceToolbarView) && actions.Arrange != nil)
		})
	})
}

func canvasPill(c *ui.Context, label string, theme *ui.Theme, opacity float32) ui.Element {
	return ui.Row(c.Key(label)).Role(ui.RoleToolbar).Label(label).AlignItems(ui.Center).Gap(4).Padding(6).
		Radius(24).Border(1, theme.Border).Background(canvasShellCard(theme).Alpha(opacity)).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16))
}

func canvasIconControl(c *ui.Context, label string, icon *ui.SVG, pressed, enabled bool, theme *ui.Theme) ui.Element {
	button := ui.ButtonBase(c.Key(label)).Label(label).Size(36, 36).Radius(18).Disabled(!enabled)
	if pressed {
		button.Background(canvasPrimarySoft(theme))
	} else if button.Hovered() {
		button.Background(theme.SurfaceHover)
	}
	return button.Draw(func(p *ui.Painter, bounds ui.Rect) {
		ink := theme.Text
		if !enabled {
			ink = ink.Alpha(.4)
		} else if !pressed && !button.Hovered() && !button.Focused() {
			ink = ink.Alpha(.75)
		}
		side := min(16, bounds.W-18)
		p.Icon(icon, ui.Rect{X: bounds.X + (bounds.W-side)/2, Y: bounds.Y + (bounds.H-side)/2, W: side, H: side}, ink)
	})
}

func canvasPrimarySoft(theme *ui.Theme) ui.Color {
	if theme.Dark {
		return ui.RGBA(0, 103, 198, .15)
	}
	return ui.RGB(234, 243, 252)
}

func canvasShortcut(actions workspaceActions, id string) shortcutChord {
	if actions.CanvasShortcut == nil {
		return shortcutChord{}
	}
	return actions.CanvasShortcut(id)
}

func canvasControlHint(c *ui.Context, button ui.Element, label string, shortcut shortcutChord, below bool) {
	if shortcut.key != ui.KeyUnknown {
		button.KeyShortcuts(shortcut.mods, shortcut.key)
		button.Description(label + " · " + displayShortcutText(shortcut.label()))
	} else {
		button.Description(label)
	}
	theme := c.Theme()
	ui.TooltipBase(c, button, func(tip ui.Element) {
		if below {
			tip.AttachTo(button, ui.AnchorBottom, ui.AnchorTop).Margin(6, 0, 0, 0)
		} else {
			tip.AttachTo(button, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0)
		}
		tip.Padding(6, 10).Gap(8).AlignItems(ui.Center).Radius(6).Background(canvasShellCard(theme)).
			Border(1, theme.Border).Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, .16)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, label).FontSize(12).FontWeight(550)
				if shortcut.key != ui.KeyUnknown {
					shortcutKeycaps(c, shortcut.label())
				}
			})
		})
	})
}

func canvasFocusExit(c *ui.Context, toggle func(), shortcut shortcutChord, theme *ui.Theme) {
	_, height := c.Size()
	exit := ui.ButtonBase(c.Key("exit-focus-canvas")).Absolute().ZIndex(40).Left(0).Top(max(0, height/2-24)).
		Label("Exit Focus Canvas").Height(48).Width(8).Radius(0, 24, 24, 0).Opacity(.55).
		Background(canvasShellCard(theme).Alpha(.70)).Border(1, theme.Border).
		Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, .14)).Disabled(toggle == nil)
	canvasControlHint(c, exit, "Exit Focus Canvas", shortcut, false)
	if exit.Hovered() || exit.Focused() {
		exit.Width(192).Opacity(1).Background(canvasShellCard(theme).Alpha(.90)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(0, 8).Children(func() {
				ui.Icon(c, panelRightIcon).Size(16, 16)
				ui.Text(c, "Exit Focus Canvas").FontSize(12).FontWeight(550).SingleLine()
			})
		})
	}
	if exit.Clicked() && toggle != nil {
		toggle()
	}
}

func canvasShellNotice(c *ui.Context, actions workspaceActions, errorText string, loading bool, theme *ui.Theme) {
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
	ui.Row(c.Key("canvas-notice")).Absolute().ZIndex(31).PassThrough().Left(12).Right(12).Top(64).Justify(ui.Center).Children(func() {
		ui.Row(c).MaxWidth(620).AlignItems(ui.Center).Gap(12).Padding(8, 12).Radius(6).Background(canvasShellCard(theme)).
			Border(1, border).Role(role).Children(func() {
			ui.Text(c, message).Wrap().Shrink(1)
			if actions.ReconciliationRequired && ui.Button(c, "Reload canvas").Disabled(actions.ReloadCanvas == nil).Clicked() && actions.ReloadCanvas != nil {
				actions.ReloadCanvas()
			}
			if canDismiss && ui.Button(c, "Dismiss").Clicked() {
				*dismissed = message
			}
		})
	})
}

func canvasShellBackground(theme *ui.Theme) ui.Color {
	if theme.Dark {
		return ui.RGB(15, 15, 17)
	}
	return ui.RGB(249, 249, 248)
}

func canvasShellCard(theme *ui.Theme) ui.Color {
	if theme.Dark {
		return ui.RGB(24, 24, 27)
	}
	return ui.RGB(255, 255, 255)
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
	color := ui.RGB(171, 171, 177)
	if dark {
		color = ui.RGB(77, 77, 82)
	}
	for y := start(viewport.Y); y < bounds.H; y += step {
		for x := start(viewport.X); x < bounds.W; x += step {
			p.Fill(ui.Rect{X: bounds.X + x, Y: bounds.Y + y, W: dot, H: dot}, color, dot/2)
		}
	}
}

func canvasEmptyCard(c *ui.Context, hasAssets bool, theme *ui.Theme) {
	hint := "Import media or drop files onto the canvas."
	if hasAssets {
		hint = "Drag an asset from Assets onto the canvas."
	}
	ui.Column(c.Key("canvas-empty-overlay")).Absolute().PassThrough().Top(0).Bottom(0).Left(32).Right(32).
		Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c.Key("canvas-empty-card")).PassThrough().FillWidth().MaxWidth(384).Padding(20).Radius(12).
			Background(theme.Surface).Border(1, theme.Border).Children(func() {
			ui.Text(c, "Start with an asset").Role(ui.RoleHeading).FontSize(14).FontWeight(600)
			ui.Text(c, hint).Margin(4, 0, 0, 0).FontSize(12).Wrap().TextColor(theme.TextMuted)
			ui.Text(c, "Ctrl/Cmd-drag image → image to create a relationship.").Margin(16, 0, 0, 0).
				FontSize(12).Wrap().TextColor(theme.TextMuted)
		})
	})
}
