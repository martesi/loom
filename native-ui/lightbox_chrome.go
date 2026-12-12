package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderLightboxChrome(s *lightboxState, model func() lightboxViewSnapshot, stageWidth func() float32, open *ui.Signal[bool]) {
	// Shrink only when needed so Close and the toolbar stay reachable.
	buttonSize := func() float32 { return min(36, max(24, (stageWidth()-122)/9)) }
	enabled := func() bool { return false }
	ui.Box().Style(style.Position(style.Absolute), style.Top(16), style.Left(16)).Children(func() {
		lightboxIconButton(func() string { return "Close preview" }, "Escape", lightboxCloseIcon, func() float32 { return 36 }, 16, enabled).
			OnClick(func() { open.Set(false) })
	})
	ui.Row().Style(style.Position(style.Absolute), style.Top(16), style.Right(16), style.Height(44), style.Padding(4), style.Gap(2),
		style.Align(style.Center), style.Radius(32), style.Background(style.RGBA(0, 0, 0, .6))).
		Role(ui.RoleToolbar).Label("Preview actions").Children(func() {
		button := func(label, hint string, icon *ui.SVG, iconSize float32, disabled func() bool, fn func()) {
			lightboxIconButton(func() string { return label }, hint, icon, buttonSize, iconSize, disabled).
				OnClick(func() { d.runOnUI(fn) })
		}
		divider := func() {
			ui.Box().Style(style.Width(1), style.Height(20), style.Margin(0, 4), style.Background(style.RGBA(255, 255, 255, .15)))
		}
		button("Back", "", lightboxBackIcon, 16, func() bool { return !model().back }, func() { d.lightboxHistoryOnUI(true) })
		button("Forward", "", lightboxForwardIcon, 16, func() bool { return !model().forward }, func() { d.lightboxHistoryOnUI(false) })
		button("Previous image", "←", lightboxPreviousIcon, 20, func() bool { return !model().previous }, func() { d.stepLightboxOnUI(-1) })
		button("Next image", "→", lightboxNextIcon, 20, func() bool { return !model().previous }, func() { d.stepLightboxOnUI(1) })
		divider()
		noPreview := func() bool { return model().bitmap == nil }
		button("Zoom in", "+", lightboxZoomInIcon, 16, noPreview, func() {
			s.zoomAtCenter(s.camera.zoom * lightboxZoomMultiplier)
			s.stage.Repaint()
		})
		button("Zoom out", "−", lightboxZoomOutIcon, 16, noPreview, func() {
			s.zoomAtCenter(s.camera.zoom / lightboxZoomMultiplier)
			s.stage.Repaint()
		})
		button("Copy image", "", lightboxCopyIcon, 16, func() bool { return !model().copyReady }, func() { d.copyLightboxPreviewOnUI(s) })
		button("Download", "", lightboxDownloadIcon, 16, func() bool { return !model().exportReady }, func() { d.saveLightboxOriginalOnUI(s) })
		divider()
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
	ui.Column().Style(style.Position(style.Absolute), style.Bottom(24), style.Left(12), style.Right(12), style.Gap(6), style.Align(style.Center)).
		IgnoreInput(true).Children(func() {
		statuses := []func() string{
			func() string {
				if model().thumbnailOnly {
					return "Thumbnail only"
				}
				return ""
			},
			func() string {
				if !service.LightboxExportSupported() {
					return "Saving originals is unavailable on this platform."
				}
				return model().exportStatus
			},
			func() string { return model().copyStatus },
		}
		for _, status := range statuses {
			ui.Show(func() bool { return status() != "" }, func() {
				ui.Text(status).Role(ui.RoleStatus).Style(style.FontSize(12), style.Padding(8, 16), style.Radius(24),
					style.Background(style.RGBA(0, 0, 0, .7)), style.TextColor(lightboxWhite))
			})
		}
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
