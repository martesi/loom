package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderLightboxChrome(s *lightboxState, asset service.LibraryRow, stageWidth float32, open *ui.Signal[bool]) {
	// The original toolbar overlaps Close with its 300 px info panel open at
	// 680 px. Shrink only in that state so all controls remain reachable.
	buttonSize := min(36, max(24, (stageWidth-122)/9))
	ui.Box().Style(style.Position(style.Absolute), style.Top(16), style.Left(16)).Children(func() {
		// TODO(mygo 1.0): this handler changes *open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		lightboxIconButton("Close preview", "Escape", lightboxCloseIcon, 36, 16, false, false).OnClick(func() {
			open.Set(false)
		})
	})
	ui.Row().Style(style.Position(style.Absolute), style.Top(16), style.Right(16), style.Height(44), style.Padding(4), style.Gap(2), style.Align(style.Center), style.Radius(32), style.Background(style.RGBA(0, 0, 0, .6))).Role(ui.RoleToolbar).Label("Preview actions").Children(func() {
		button := func(label, hint string, icon *ui.SVG, iconSize float32, disabled bool, fn func()) {
			lightboxIconButton(label, hint, icon, buttonSize, iconSize, disabled, false).OnClick(func() {
				d.runOnUI(fn)
			})
		}
		divider := func() {
			ui.Box().Style(style.Width(1), style.Height(20), style.Margin(0, 4), style.Background(style.RGBA(255, 255, 255, .15)))
		}
		button("Back", "", lightboxBackIcon, 16, len(s.back) == 0, func() { d.lightboxHistoryOnUI(true) })
		button("Forward", "", lightboxForwardIcon, 16, len(s.forward) == 0, func() { d.lightboxHistoryOnUI(false) })
		button("Previous image", "←", lightboxPreviousIcon, 20, len(s.position.deck) < 2, func() { d.stepLightboxOnUI(-1) })
		button("Next image", "→", lightboxNextIcon, 20, len(s.position.deck) < 2, func() { d.stepLightboxOnUI(1) })
		divider()
		button("Zoom in", "+", lightboxZoomInIcon, 16, s.bitmap == nil, func() {
			s.zoomAtCenter(s.camera.zoom * lightboxZoomMultiplier)
			s.stage.Repaint()
		})
		button("Zoom out", "−", lightboxZoomOutIcon, 16, s.bitmap == nil, func() {
			s.zoomAtCenter(s.camera.zoom / lightboxZoomMultiplier)
			s.stage.Repaint()
		})
		button("Copy image", "", lightboxCopyIcon, 16, !d.canCopyLightboxPreviewOnUI(s), func() { d.copyLightboxPreviewOnUI(s) })
		button("Download", "", lightboxDownloadIcon, 16, s.export != nil || d.lightboxSavePending || !d.lightboxExportReadyOnUI(s, asset),
			func() { d.saveLightboxOriginalOnUI(s) })
		divider()
		infoLabel := "Show info panel"
		if s.info {
			infoLabel = "Hide info panel"
		}
		// TODO(mygo 1.0): lightboxIconButton no longer takes a context: give the key to the element it makes with .Key
		info := lightboxIconButton(infoLabel, "I", lightboxInfoIcon, buttonSize, 16, false, s.info).
			Role(ui.RoleToggleButton).Checked(s.info)
		info.OnClick(func() {
			d.runOnUI(func() { d.toggleLightboxInfoOnUI(s) })
		})
	})

	copyStatus, exportStatus := s.copyStatus, s.exportStatus
	if !service.LightboxExportSupported() {
		exportStatus = "Saving originals is unavailable on this platform."
	}
	thumbnailStatus := ""
	if s.thumbnailOnly {
		thumbnailStatus = "Thumbnail only"
	}
	if thumbnailStatus == "" && copyStatus == "" && exportStatus == "" {
		return
	}
	ui.Column().Style(style.Position(style.Absolute), style.Bottom(24), style.Left(12), style.Right(12), style.Gap(6), style.Align(style.Center)).IgnoreInput(true).
		Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, status := range []string{thumbnailStatus, exportStatus, copyStatus} {
				if status != "" {
					ui.Text(status).Role(ui.RoleStatus).Style(style.FontSize(12), style.Padding(8, 16), style.Radius(24), style.Background(style.RGBA(0, 0, 0, .7)), style.TextColor(lightboxWhite))
				}
			}
		})
}

func lightboxIconButton(label, shortcut string, icon *ui.SVG, size, iconSize float32, disabled, selected bool) ui.Element {
	button := ui.ButtonBase().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(size/2)).Label(label).Disabled(disabled).DimDisabled(false).
		FocusRingColor(lightboxWhite)
	if selected {
		button.Style(style.Background(style.RGBA(255, 255, 255, .2)))
	} else if !disabled {
		button.Style(style.Hover(style.Background(style.RGBA(255, 255, 255, .2))))
	}
	ink := lightboxWhite
	if disabled {
		ink = style.RGBA(255, 255, 255, .315)
	}
	button.Children(func() {
		ui.Icon(icon).Style(style.Width(iconSize), style.Height(iconSize), style.TextColor(ink))
	})
	lightboxTooltip(button, label, shortcut)
	return button
}

func lightboxTooltip(anchor ui.Element, label, shortcut string) {
	if shortcut != "" {
		anchor.Description(shortcut)
		label += "  " + shortcut
	}
	ui.TooltipBase(anchor, label, func(tip ui.Element) {
		tip.Style(style.Padding(6, 9), style.Radius(6), style.Background(lightboxInfoSurface),
			style.TextColor(lightboxWhite), style.FontSize(12)).
			Children(func() { ui.Text(label) })
	})
}
