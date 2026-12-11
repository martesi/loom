package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderLightbox(c *ui.Context) {
	s := d.lightbox
	if s == nil {
		return
	}
	if s.repository != d.workspace || d.loading {
		d.dismissLightboxOnUI()
		return
	}
	open := true
	modal := ui.Modal(c, &open, func() {
		if c.Shortcut(0, ui.KeyLeft) {
			if s.camera.zoom > 1 {
				s.camera.pan(lightboxKeyboardPan, 0)
			} else {
				d.stepLightboxOnUI(-1)
			}
		}
		if c.Shortcut(0, ui.KeyRight) {
			if s.camera.zoom > 1 {
				s.camera.pan(-lightboxKeyboardPan, 0)
			} else {
				d.stepLightboxOnUI(1)
			}
		}
		if s.camera.zoom > 1 && c.Shortcut(0, ui.KeyUp) {
			s.camera.pan(0, lightboxKeyboardPan)
		}
		if s.camera.zoom > 1 && c.Shortcut(0, ui.KeyDown) {
			s.camera.pan(0, -lightboxKeyboardPan)
		}
		if s.bitmap != nil {
			if c.Shortcut(ui.Cmd, ui.KeyEqual) || c.Shortcut(ui.Shift, ui.KeyEqual) {
				s.camera.changeZoom(s.camera.zoom*lightboxZoomMultiplier, 0, 0)
			}
			if c.Shortcut(0, ui.KeyMinus) {
				s.camera.changeZoom(s.camera.zoom/lightboxZoomMultiplier, 0, 0)
			}
			if c.Shortcut(ui.Cmd, ui.Key0) {
				s.camera.changeZoom(1, 0, 0)
			}
		}
		if c.Shortcut(0, ui.KeyI) && !c.ShortcutRepeated() {
			d.toggleLightboxInfoOnUI(s)
		}
		width, height := c.Size()
		// Modal leaves five theme spaces on each side, then adds its own padding.
		inset := c.Theme().Space(20)
		ui.Column(c).Width(max(0, width-inset)).Height(max(0, height-inset)).Clip().Background(c.Theme().Surface).
			Children(func() {
				asset, _ := s.asset(s.position.id)
				// These text buttons do not need tooltips. MyGo dismisses a
				// focused tooltip before the modal on Escape.
				ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(8, 12).Gap(6).Children(func() {
					if ui.Button(c, "Close").Label("Close preview").Clicked() {
						open = false
					}
					ui.Spacer(c).Grow(1)
					if ui.Button(c, "Previous").Label("Previous image").Disabled(len(s.position.deck) < 2).Clicked() {
						d.stepLightboxOnUI(-1)
					}
					if ui.Button(c, "Next").Label("Next image").Disabled(len(s.position.deck) < 2).Clicked() {
						d.stepLightboxOnUI(1)
					}
					if ui.Button(c, "Zoom out").Label("Zoom out image").Disabled(s.bitmap == nil || s.camera.zoom <= 1).Clicked() {
						s.camera.changeZoom(s.camera.zoom/lightboxZoomMultiplier, 0, 0)
					}
					if ui.Button(c, "Zoom in").Label("Zoom in image").Disabled(s.bitmap == nil || s.camera.zoom >= s.camera.maxZoom()).Clicked() {
						s.camera.changeZoom(s.camera.zoom*lightboxZoomMultiplier, 0, 0)
					}
					if ui.Button(c, "Image info").Clicked() {
						d.toggleLightboxInfoOnUI(s)
					}
				})
				ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(4, 12).Gap(6).Children(func() {
					if ui.Button(c, "Preview back").Disabled(len(s.back) == 0).Clicked() {
						d.lightboxHistoryOnUI(true)
					}
					if ui.Button(c, "Preview forward").Disabled(len(s.forward) == 0).Clicked() {
						d.lightboxHistoryOnUI(false)
					}
					ui.Spacer(c).Grow(1)
					if ui.Button(c, "Save original").Disabled(s.export != nil || d.lightboxSavePending || !d.lightboxExportReadyOnUI(s, asset)).Clicked() {
						d.saveLightboxOriginalOnUI(s)
					}
					if ui.Button(c, "Copy preview").Disabled(!d.canCopyLightboxPreviewOnUI(s)).Clicked() {
						d.copyLightboxPreviewOnUI(s)
					}
				})
				ui.Row(c).FillWidth().Padding(6, 12).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, asset.FileName).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
					ui.Textf(c, "%d / %d", slices.Index(s.position.deck, s.position.id)+1, len(s.position.deck)).
						TextColor(c.Theme().TextMuted)
					ui.Textf(c, "%.0f%%", s.camera.zoom*100).TextColor(c.Theme().TextMuted)
				})
				if !service.LightboxExportSupported() {
					ui.Text(c, "Saving originals is unavailable on this platform.").FillWidth().Wrap().TextColor(c.Theme().TextMuted)
				} else if s.exportStatus != "" {
					ui.Text(c, s.exportStatus).FillWidth().Wrap().TextColor(c.Theme().TextMuted)
				}
				if s.copyStatus != "" {
					ui.Text(c, s.copyStatus).FillWidth().Wrap().TextColor(c.Theme().TextMuted)
				}
				ui.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
					stage := ui.Box(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Clip().
						Background(c.Theme().Background).Role(ui.RoleRegion).Label("Preview image")
					if s.bitmap == nil {
						stage.Center().Children(func() { ui.Text(c, s.status).TextColor(c.Theme().TextMuted) })
					} else {
						stage.Draw(func(p *ui.Painter, bounds ui.Rect) {
							placement := s.camera.imageBounds(bounds)
							if s.camera.zoom == 1 {
								placement.X += s.swipe.paintOffset(p)
							}
							p.Clip(bounds, 0, func() { p.Image(s.bitmap, placement, ui.Contain) })
						}).HandleInput(func(event ui.InputEvent) bool {
							return d.lightboxStageInput(s, event)
						})
					}
					if s.info {
						d.renderLightboxInfo(c, asset)
					}
				})
			})
	})
	modal.Label("Image preview")
	if modal.Dismissed() || !open {
		d.dismissLightboxOnUI()
		d.pageFocus.Focus(c)
	}
}
