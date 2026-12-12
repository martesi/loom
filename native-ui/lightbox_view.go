package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

const lightboxInfoWidth = 300

var (
	lightboxSurface     = style.RGBA(21, 20, 20, 1)
	lightboxInfoSurface = style.RGBA(32, 32, 32, 1)
	lightboxWhite       = style.RGBA(255, 255, 255, .9)
)

func (d *Desktop) renderLightbox() {
	c := ui.Current()
	s := d.lightbox
	if s == nil {
		return
	}
	if s.repository != d.workspace || d.loading {
		d.dismissLightboxOnUI()
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	size := c.Size().Get()
	width := size.Width
	open := ui.NewSignal(true)
	ui.DialogBase(open, func(_, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Size is an attribute now: put s.Width(…), s.Height(…) in the element's Style, given a signal or a function of the state
		panel.Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Background(lightboxSurface)).Label("Image preview")
		// Escape closes the viewer, even while a toolbar tooltip is open.
		ui.Shortcut(0, ui.KeyEscape, func() { open.Set(false) })
		d.lightboxShortcuts(s)

		asset, _ := s.asset(s.position.id)
		stageWidth := width
		if s.info {
			stageWidth -= lightboxInfoWidth
		}
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			// TODO(mygo 1.0): .Width(max(0, stageWidth)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(max(0, stageWidth)), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				d.renderLightboxStage(s, asset)
				d.renderLightboxChrome(s, asset, stageWidth, open)
			})
			if s.info {
				d.renderLightboxInfo(asset)
			}
		})
	})
	d.watchDialogClose(open, nil, func() {
		if d.lightbox == s {
			d.dismissLightboxOnUI()
			d.pageFocus.Focus()
		}
	})
}

func (d *Desktop) lightboxShortcuts(s *lightboxState) {
	c := ui.Current()
	key := func(mods ui.Modifiers, key ui.Key, action func()) {
		ui.Shortcut(mods, key, func() {
			d.runOnUI(func() {
				if d.lightbox != s {
					return
				}
				action()
				s.stage.Repaint()
			})
		})
	}
	key(0, ui.KeyLeft, func() {
		if s.camera.zoom > 1 {
			s.camera.pan(lightboxKeyboardPan, 0)
		} else {
			d.stepLightboxOnUI(-1)
		}
	})
	key(0, ui.KeyRight, func() {
		if s.camera.zoom > 1 {
			s.camera.pan(-lightboxKeyboardPan, 0)
		} else {
			d.stepLightboxOnUI(1)
		}
	})
	key(0, ui.KeyUp, func() {
		if s.camera.zoom > 1 {
			s.camera.pan(0, lightboxKeyboardPan)
		}
	})
	key(0, ui.KeyDown, func() {
		if s.camera.zoom > 1 {
			s.camera.pan(0, -lightboxKeyboardPan)
		}
	})
	zoom := func(factor float64) func() {
		return func() {
			if s.bitmap != nil {
				s.zoomAtCenter(s.camera.zoom * factor)
			}
		}
	}
	key(ui.Cmd, ui.KeyEqual, zoom(lightboxZoomMultiplier))
	key(ui.Shift, ui.KeyEqual, zoom(lightboxZoomMultiplier))
	key(0, ui.KeyMinus, zoom(1/lightboxZoomMultiplier))
	key(ui.Cmd, ui.Key0, func() {
		if s.bitmap != nil {
			s.zoomAtCenter(1)
		}
	})
	for _, mods := range []ui.Modifiers{0, ui.Shift} {
		key(mods, ui.KeyI, func() {
			if !c.ShortcutRepeated() {
				d.toggleLightboxInfoOnUI(s)
			}
		})
	}
}

func (d *Desktop) renderLightboxStage(s *lightboxState, asset service.LibraryRow) {
	stage := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).
		Role(ui.RoleRegion).Label("Preview image").Description(asset.FileName).Ref(&s.stage)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.bitmap == nil {
		// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
		stage.Style(style.Justify(style.Center), style.Align(style.Center)).Children(func() { ui.Text(s.status).Style(style.TextColor(lightboxWhite)).Role(ui.RoleStatus) })
		return
	}
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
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
	})
	bindSurfaceInput(stage, stage, func(event surfaceInput) bool {
		handled := d.lightboxStageInput(s, event)
		if handled {
			stage.Repaint()
		}
		return handled
	})
}
