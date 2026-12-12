package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderLightboxChrome(c *ui.Context, s *lightboxState, asset service.LibraryRow, stageWidth float32, open *bool) {
	// The original toolbar overlaps Close with its 300 px info panel open at
	// 680 px. Shrink only in that state so all controls remain reachable.
	buttonSize := min(36, max(24, (stageWidth-122)/9))
	ui.Box(c).Absolute().Top(16).Left(16).Children(func() {
		if lightboxIconButton(c, "Close preview", "Escape", lightboxCloseIcon, 36, 16, false, false).Clicked() {
			*open = false
		}
	})
	ui.Row(c).Absolute().Top(16).Right(16).Height(44).Padding(4).Gap(2).AlignItems(ui.Center).Radius(32).
		Background(ui.RGBA(0, 0, 0, .6)).Role(ui.RoleToolbar).Label("Preview actions").Children(func() {
		button := func(label, hint string, icon *ui.SVG, iconSize float32, disabled bool) bool {
			return lightboxIconButton(c, label, hint, icon, buttonSize, iconSize, disabled, false).Clicked()
		}
		divider := func() {
			ui.Box(c).Size(1, 20).Margin(0, 4).Background(ui.RGBA(255, 255, 255, .15))
		}
		if button("Back", "", lightboxBackIcon, 16, len(s.back) == 0) {
			d.lightboxHistoryOnUI(true)
		}
		if button("Forward", "", lightboxForwardIcon, 16, len(s.forward) == 0) {
			d.lightboxHistoryOnUI(false)
		}
		if button("Previous image", "←", lightboxPreviousIcon, 20, len(s.position.deck) < 2) {
			d.stepLightboxOnUI(-1)
		}
		if button("Next image", "→", lightboxNextIcon, 20, len(s.position.deck) < 2) {
			d.stepLightboxOnUI(1)
		}
		divider()
		if button("Zoom in", "+", lightboxZoomInIcon, 16, s.bitmap == nil) {
			s.zoomAtCenter(s.camera.zoom * lightboxZoomMultiplier)
		}
		if button("Zoom out", "−", lightboxZoomOutIcon, 16, s.bitmap == nil) {
			s.zoomAtCenter(s.camera.zoom / lightboxZoomMultiplier)
		}
		if button("Copy image", "", lightboxCopyIcon, 16, !d.canCopyLightboxPreviewOnUI(s)) {
			d.copyLightboxPreviewOnUI(s)
		}
		if button("Download", "", lightboxDownloadIcon, 16, s.export != nil || d.lightboxSavePending || !d.lightboxExportReadyOnUI(s, asset)) {
			d.saveLightboxOriginalOnUI(s)
		}
		divider()
		infoLabel := "Show info panel"
		if s.info {
			infoLabel = "Hide info panel"
		}
		info := lightboxIconButton(c.Key("info"), infoLabel, "I", lightboxInfoIcon, buttonSize, 16, false, s.info).
			Role(ui.RoleToggleButton).Checked(s.info)
		if info.Clicked() {
			d.toggleLightboxInfoOnUI(s)
		}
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
	ui.Column(c).Absolute().Bottom(24).Left(12).Right(12).Gap(6).AlignItems(ui.Center).IgnoreInput(true).
		Children(func() {
			for _, status := range []string{thumbnailStatus, exportStatus, copyStatus} {
				if status != "" {
					ui.Text(c, status).Role(ui.RoleStatus).Wrap().FontSize(12).Padding(8, 16).Radius(24).
						Background(ui.RGBA(0, 0, 0, .7)).TextColor(lightboxWhite)
				}
			}
		})
}

func lightboxIconButton(c *ui.Context, label, shortcut string, icon *ui.SVG, size, iconSize float32, disabled, selected bool) ui.Element {
	button := ui.ButtonBase(c).Size(size, size).Shrink(0).Center().Radius(size / 2).Label(label).Disabled(disabled).DimDisabled(false).
		FocusRingColor(lightboxWhite)
	if selected || button.Hovered() && !disabled {
		button.Background(ui.RGBA(255, 255, 255, .2))
	}
	ink := lightboxWhite
	if disabled {
		ink = ui.RGBA(255, 255, 255, .315)
	}
	button.Children(func() { ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(ink) })
	lightboxTooltip(c, button, label, shortcut)
	return button
}

func lightboxTooltip(c *ui.Context, anchor ui.Element, label, shortcut string) {
	if shortcut != "" {
		anchor.Description(shortcut)
		label += "  " + shortcut
	}
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(6, 0, 0, 0).Padding(6, 9).
			Radius(6).Background(lightboxInfoSurface).TextColor(lightboxWhite).FontSize(12).
			Children(func() { ui.Text(c, label) })
	})
}
