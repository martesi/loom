package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func lightboxInfoWidth(w float32) float32 {
	if w < 900 {
		return 248
	}
	return 272
}

var (
	lightboxSurface     = style.RGBA(17, 17, 17, 1)
	lightboxInfoSurface = style.RGBA(24, 24, 27, 1)
	lightboxWhite       = style.RGBA(255, 255, 255, .9)
)

type lightboxViewSnapshot struct {
	revealNotice                                 revealErrorNotice
	index                                        int64
	filename, status, copyStatus, originalNotice string
	info, thumbnailOnly, previous, back, forward bool
	originalUnavailable                          bool
	sourceW, sourceH                             int
	fileReady                                    bool
	bitmap                                       *ui.Bitmap
	tiles                                        *lightboxTiles
	relatedPosterRevision, originalNoticeRequest uint64
	neighbors                                    [2]lightboxNeighbor
}

type lightboxProjection struct {
	context *ui.Context
	signal  *ui.Signal[lightboxViewSnapshot]
	last    lightboxViewSnapshot
}

func (d *Desktop) lightboxSnapshotOnUI(s *lightboxState) lightboxViewSnapshot {
	asset, _ := s.asset(s.position.id)
	return lightboxViewSnapshot{
		revealNotice: s.revealNotice, index: s.position.id, filename: asset.FileName, status: s.status, copyStatus: s.copyStatus, originalNotice: s.originalNotice,
		info: s.info, thumbnailOnly: s.thumbnailOnly, previous: len(s.position.deck) > 1, back: len(s.back) > 0, forward: len(s.forward) > 0,
		originalUnavailable: s.originalUnavailable, originalNoticeRequest: s.reportedRequest, sourceW: s.camera.sourceW, sourceH: s.camera.sourceH,
		fileReady: !s.viewOnly && s.fileCheck == nil && validNativeAssetFilePath(asset),
		bitmap:    s.bitmap, tiles: s.tiles, neighbors: s.neighbors, relatedPosterRevision: s.relatedPosterRevision,
	}
}

func (d *Desktop) publishLightboxOnUI() {
	s := d.lightbox
	if s == nil || s.projection == nil {
		return
	}
	p := s.projection
	next := d.lightboxSnapshotOnUI(s)
	if next == p.last {
		return
	}
	p.last = next
	d.deferUIEffect(func() {
		p.context.Post(func() {
			// Native dialogs can pump input before earlier effects post. Read
			// the latest snapshot so a canceled picker cannot leave Save disabled.
			d.uiMu.Lock()
			current, mounted := p.last, d.lightbox == s && s.projection == p
			d.uiMu.Unlock()
			if mounted {
				p.signal.Set(current)
			}
		})
	})
}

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
	initial := d.lightboxSnapshotOnUI(s)
	p := &lightboxProjection{c, ui.NewSignal(initial), initial}
	s.projection = p
	model := p.signal.Get
	open := ui.NewSignal(true)
	ui.DialogBase(open, func(_, panel ui.Element) {
		panel.Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Background(lightboxSurface)).
			Label("Image preview")
		panel.OnKey(func(event ui.KeyEvent) bool {
			if event.Key != ui.KeyEscape || event.Mods != 0 {
				return false
			}
			var dismissed bool
			d.runOnUI(func() { dismissed = d.dismissLightboxNoticeOnUI(s, false) })
			if !dismissed {
				open.Set(false)
			}
			return true
		})
		d.lightboxShortcuts(s)
		stageWidth := func() float32 {
			width := c.Size().Get().Width
			if model().info {
				width -= lightboxInfoWidth(width)
			}
			return max(0, width)
		}
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Width(stageWidth), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				d.renderLightboxStage(s, model)
				d.renderLightboxChrome(s, model, stageWidth, open)
				errorNotice(func() errorNoticeContent {
					current := model()
					if current.revealNotice.visible() {
						return current.revealNotice.content()
					}
					title := lightboxOriginalErrorTitle
					if current.originalUnavailable {
						title = lightboxOpenErrorTitle
					}
					return errorNoticeContent{title, current.originalNotice, current.originalNoticeRequest}
				}, stageWidth, func() bool { return true }, true, func(restore bool) {
					d.runOnUI(func() { d.dismissLightboxNoticeOnUI(s, restore) })
				})
			})
			ui.Show(func() bool { return model().info }, func() {
				ui.DynamicOn(func() int64 { return model().index }, func(id int64) {
					if asset, ok := s.asset(id); ok {
						d.renderLightboxInfo(asset, func() uint64 { return model().relatedPosterRevision })
					}
				})
			})
		})
	})
	d.watchDialogClose(open, nil, func() {
		if d.lightbox == s {
			d.dismissLightboxOnUI()
			d.restoreLightboxAssetOpenerOnUI(s)
		}
	})
}

// Only a dismissal of this live dialog restores its original asset row.
// Navigation also dismisses Lightbox but must not give focus to a new repo.
func (d *Desktop) restoreLightboxAssetOpenerOnUI(s *lightboxState) {
	opener := s.assetOpener
	if opener.id == 0 {
		return
	}
	for p := range d.presentations {
		d.deferUIEffect(func() {
			p.context.Post(func() {
				d.uiMu.Lock()
				current := !d.closed && !d.loading && d.workspace == s.repository &&
					d.generation == opener.generation && d.page == opener.page &&
					d.assetFolder == s.folder && d.lightbox == nil &&
					(opener.page == assetsPage || d.drawerAssetsVisibleOnUI())
				d.uiMu.Unlock()
				if current {
					p.lightboxReturnRow.Set(opener.id)
					p.context.Post(func() { p.lightboxReturnRow.Set(0) })
				}
			})
		})
	}
}

func (d *Desktop) dismissLightboxNoticeOnUI(s *lightboxState, restore bool) bool {
	if d.lightbox != s || s.originalNotice == "" && !s.revealNotice.visible() {
		return false
	}
	trigger := s.closeTrigger
	if s.revealNotice.visible() {
		trigger = s.revealNotice.trigger
	}
	s.revealNotice = revealErrorNotice{}
	s.originalNotice = ""
	if restore {
		trigger.Focus(ui.FocusOptions{PreventScroll: true})
	}
	return true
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
			if s.hasImage() {
				s.zoomAtCenter(s.camera.zoom * factor)
			}
		}
	}
	key(ui.Cmd, ui.KeyEqual, zoom(lightboxZoomMultiplier))
	key(ui.Shift, ui.KeyEqual, zoom(lightboxZoomMultiplier))
	key(0, ui.KeyMinus, zoom(1/lightboxZoomMultiplier))
	key(ui.Cmd, ui.Key0, func() {
		if s.hasImage() {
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

func (d *Desktop) renderLightboxStage(s *lightboxState, model func() lightboxViewSnapshot) {
	stage := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0),
		style.Overflow(style.Clip), style.Justify(style.Center), style.Align(style.Center)).
		Role(ui.RoleRegion).Label("Preview image").Description(func() string { return model().filename }).Ref(&s.stage)
	stage.Children(func() {
		ui.Show(func() bool { return !model().hasImage() }, func() {
			ui.Show(func() bool { return !model().originalUnavailable }, func() {
				ui.Text(func() string { return model().status }).Style(style.TextColor(lightboxWhite)).Role(ui.RoleStatus)
			})
			ui.Show(func() bool { return model().originalUnavailable }, func() {
				ui.Column().Style(style.Width(340), style.MaxWidth(style.Percent(90)), style.Padding(24, 20), style.Gap(6), style.Align(style.Center),
					style.Radius(12), style.Background(lightboxInfoSurface), style.BorderWidth(1), style.BorderColor(style.RGBA(39, 39, 42, 1))).
					Children(func() {
						ui.Box().Style(style.Width(44), style.Height(44), style.Margin(0, 0, 6), style.Radius(12),
							style.Background(style.RGBA(239, 68, 68, .15)), style.BorderWidth(1), style.BorderColor(style.RGBA(239, 68, 68, .3)),
							style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Icon(lightboxUnavailableIcon).AccessHidden(true).Style(style.Width(20), style.Height(20), style.TextColor(style.RGBA(248, 113, 113, 1)))
						})
						ui.Text("Preview unavailable").Style(style.FontSize(13), style.FontWeight(600), style.TextColor(lightboxWhite))
						ui.Text("The original and thumbnail are unavailable.").Style(style.FontSize(11.5), style.TextColor(style.RGBA(161, 161, 170, 1)))
					})
			})
		})
	})
	ui.Watch(func() struct {
		bitmap    *ui.Bitmap
		tiles     *lightboxTiles
		neighbors [2]lightboxNeighbor
	} {
		current := model()
		return struct {
			bitmap    *ui.Bitmap
			tiles     *lightboxTiles
			neighbors [2]lightboxNeighbor
		}{current.bitmap, current.tiles, current.neighbors}
	}, func(_, _ struct {
		bitmap    *ui.Bitmap
		tiles     *lightboxTiles
		neighbors [2]lightboxNeighbor
	}) {
		stage.Repaint()
	})
	stage.Draw(func(p *ui.Painter, bounds ui.Rect) {
		if !s.hasImage() {
			return
		}
		s.advanceAnimation(p)
		placement := s.camera.imageBounds(bounds)
		offset := float32(0)
		if s.camera.zoom == 1 {
			offset = s.swipe.paintOffset(p)
			placement.X += offset
		}
		p.Clip(bounds, 0, func() {
			if s.tiles != nil {
				s.tiles.paint(p, s.bitmap, placement, bounds)
			} else {
				p.Image(s.bitmap, placement, ui.Contain)
			}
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

func (s lightboxViewSnapshot) hasImage() bool { return s.bitmap != nil || s.tiles != nil }
