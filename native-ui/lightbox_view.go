package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const lightboxInfoWidth = 300

var (
	lightboxSurface     = ui.RGBA(21, 20, 20, 1)
	lightboxInfoSurface = ui.RGBA(32, 32, 32, 1)
	lightboxWhite       = ui.RGBA(255, 255, 255, .9)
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
	width, height := c.Size()
	open := true
	dialog := ui.DialogBase(c, &open, func(_, panel ui.Element) {
		panel.Size(width, height).Clip().Background(lightboxSurface).Label("Image preview")
		// Escape closes the viewer, even while a toolbar tooltip is open.
		if c.KeyDown(ui.KeyEscape) {
			open = false
			return
		}
		d.lightboxShortcuts(c, s)

		asset, _ := s.asset(s.position.id)
		stageWidth := width
		if s.info {
			stageWidth -= lightboxInfoWidth
		}
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(max(0, stageWidth)).MinWidth(0).FillHeight().Children(func() {
				d.renderLightboxStage(c, s, asset)
				d.renderLightboxChrome(c, s, asset, stageWidth, &open)
			})
			if s.info {
				d.renderLightboxInfo(c, asset)
			}
		})
	})
	if dialog.Dismissed() || !open {
		d.dismissLightboxOnUI()
		// Folder previews use the dialog's focus return to the opening row.
		if s.folder == nil {
			d.pageFocus.Focus(c)
		}
	}
}

func (d *Desktop) lightboxShortcuts(c *ui.Context, s *lightboxState) {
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
			s.zoomAtCenter(s.camera.zoom * lightboxZoomMultiplier)
		}
		if c.Shortcut(0, ui.KeyMinus) {
			s.zoomAtCenter(s.camera.zoom / lightboxZoomMultiplier)
		}
		if c.Shortcut(ui.Cmd, ui.Key0) {
			s.zoomAtCenter(1)
		}
	}
	for _, mods := range []ui.Modifiers{0, ui.Shift} {
		if c.Shortcut(mods, ui.KeyI) && !c.ShortcutRepeated() {
			d.toggleLightboxInfoOnUI(s)
		}
	}
}

func (d *Desktop) renderLightboxStage(c *ui.Context, s *lightboxState, asset service.LibraryRow) {
	stage := ui.Box(c).Fill().MinWidth(0).MinHeight(0).Clip().
		Role(ui.RoleRegion).Label("Preview image").Description(asset.FileName)
	if s.bitmap == nil {
		stage.Center().Children(func() { ui.Text(c, s.status).TextColor(lightboxWhite).Role(ui.RoleStatus) })
		return
	}
	stage.Draw(func(p *ui.Painter, bounds ui.Rect) {
		s.advanceAnimation(p)
		placement := s.camera.imageBounds(bounds)
		offset := float32(0)
		if s.camera.zoom == 1 {
			offset = s.swipe.paintOffset(p)
			placement.X += offset
		}
		p.Clip(bounds, 0, func() {
			p.Image(s.bitmap, placement, ui.Contain)
			if offset == 0 {
				return
			}
			slot := 0
			if offset > 0 && len(s.position.deck) > 2 {
				slot = 1
			}
			neighbor := s.neighbors[slot]
			if neighbor.bitmap == nil {
				return
			}
			stage := bounds
			stage.X += offset + float32(lightboxSwipeDirection(float64(offset)))*bounds.W
			camera := lightboxCamera{zoom: 1, sourceW: neighbor.width, sourceH: neighbor.height}
			p.Image(neighbor.bitmap, camera.imageBounds(stage), ui.Contain)
		})
	}).HandleInput(func(event ui.InputEvent) bool {
		return d.lightboxStageInput(s, event)
	})
}
