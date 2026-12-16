package nativeui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) toggleLightboxInfoOnUI(s *lightboxState) {
	if s != d.lightbox {
		return
	}
	s.info = !s.info
	d.lightboxInfoOpen = s.info
	if !s.info {
		d.clearLightboxPostersOnUI(s)
	}
}

func (d *Desktop) clearLightboxPostersOnUI(s *lightboxState) {
	if len(s.relatedPosterBitmaps) != 0 {
		s.relatedPosterBitmaps = nil
		s.relatedPosterRevision++
	}
	d.deferUIEffect(d.lightboxPreview.setPosterDemand(posterScope{}, nil, nil, nil))
}

func (d *Desktop) setLightboxPosterDemandOnUI(scope posterScope, keys []canvasPosterKey) {
	if !d.posterScopeCurrentOnUI(scope) {
		return
	}
	s := scope.lightbox
	for key := range s.relatedPosterBitmaps {
		if !slices.Contains(keys, key) {
			delete(s.relatedPosterBitmaps, key)
			s.relatedPosterRevision++
		}
	}
	d.deferUIEffect(d.lightboxPreview.setPosterDemand(scope, keys, nil, nil))
}

func (d *Desktop) renderLightboxInfo(asset service.LibraryRow, posterRevision func() uint64) {
	s := d.lightbox
	scope := posterScope{lightbox: s, slide: s.position.id}
	paint := &assetPosterPaint{}
	c := ui.Current()
	sources, derived := s.repository.relations.sources[asset.ID], s.repository.relations.derived[asset.ID]
	count := len(sources) + len(derived)
	tab := ui.NewSignal(s.infoTab)
	ui.Column().Role(ui.RoleRegion).Label("Image info").Style(style.Width(func() float32 { return lightboxInfoWidth(c.Size().Get().Width) }), style.NoShrink(true), style.Height(style.Fill), style.MinHeight(0), style.Background(lightboxInfoSurface)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(14), style.Gap(12), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Text(asset.FileName).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(13), style.FontWeight(600), style.TextColor(lightboxWhite))
					ui.Text(lightboxSubtitle(asset)).Style(style.FontSize(11), style.TextColor(lightboxWhite.Alpha(.6)))
				})
				lightboxIconButton(func() string { return "Close image info" }, "", lightboxCloseIcon, func() float32 { return 24 }, 14, func() bool { return false }).OnClick(func() { d.runOnUI(func() { d.toggleLightboxInfoOnUI(s) }) })
			})
			tabs := ui.TabsBase(tab)
			tabs.List.Label("Info views").Style(style.Width(style.Fill), style.Padding(3), style.Radius(8), style.Background(style.RGBA(9, 9, 11, .75))).Children(func() {
				for _, label := range []string{"Details", fmt.Sprintf("Related · %d", count)} {
					tabs.Tab().Label(label).FocusRingColor(lightboxWhite).Style(style.Width(0), style.Grow(1), style.Height(26), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Checked(style.Background(style.RGBA(63, 63, 70, 1)))).Children(func() { ui.Text(label).Style(style.FontSize(12), style.TextColor(lightboxWhite)) })
				}
			})
		})
		ui.Watch(tab.Get, func(value, previous int) {
			s.infoTab = value
			if value == 0 && previous != 0 {
				d.runOnUI(func() {
					if d.lightbox == s {
						d.clearLightboxPostersOnUI(s)
					}
				})
			}
		})
		ui.DynamicOn(tab.Get, func(view int) {
			body := ui.ScrollView().Key(view).Style(style.Grow(1), style.Width(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Padding(14))
			if view == 1 {
				body.Draw(func(_ *ui.Painter, _ ui.Rect) { paint.len = 0 }).DrawOver(func(_ *ui.Painter, _ ui.Rect) {
					d.runOnUI(func() {
						if s.infoTab == 1 {
							d.setLightboxPosterDemandOnUI(scope, paint.keys[:paint.len])
						}
					})
				})
			}
			body.Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(18)).Children(func() {
					if view == 1 {
						if count == 0 {
							lightboxInfoValue("No related images")
						}
						d.renderLightboxRelations("Derived from", sources, true, scope, paint, posterRevision)
						d.renderLightboxRelations("Derived images", derived, false, scope, paint, posterRevision)
						return
					}
					prompt := asset.PromptText
					if prompt == "" {
						prompt = "No prompt attached"
					}
					lightboxInfoSection("Prompt", 0, func() { lightboxInfoValue(prompt) })
					lightboxInfoSection("Tags", 0, func() {
						if len(asset.Tags) == 0 {
							lightboxInfoValue("—")
							return
						}
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(5)).Children(func() {
							for _, name := range asset.Tags {
								ui.Text(name).Style(style.FontSize(11), style.Padding(3, 7), style.Radius(5), style.TextColor(lightboxWhite), style.Background(style.RGBA(63, 63, 70, .65)))
							}
						})
					})
					placed := asset.Placed
					if d.page == canvasPage && s.repository.Canvas != nil {
						placed = modeCanvasContains(s.repository.Canvas, s.repository.Mode, asset.ID)
					}
					placement := "Library"
					if placed {
						placement = "Canvas"
					}
					lightboxInfoSection("Placement", 0, func() { lightboxInfoValue(placement) })
				})
			})
		})
	})
}

func lightboxInfoSection(label string, count int, children func()) {
	if count > 0 {
		label = fmt.Sprintf("%s · %d", label, count)
	}
	ui.Column().Key(label).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Text(strings.ToUpper(label)).Role(ui.RoleHeading).Label(label).Style(style.FontSize(11), style.LineHeight(1.5), style.FontWeight(650), style.TextColor(style.RGBA(255, 255, 255, .45)))
		children()
	})
}

func lightboxInfoValue(text string) {
	ui.Text(text).Style(style.Width(style.Fill), style.FontSize(12), style.LineHeight(1.6), style.TextColor(style.RGBA(255, 255, 255, .85)))
}

func (d *Desktop) renderLightboxRelations(label string, relations []service.RelationshipInfo, source bool, scope posterScope, paint *assetPosterPaint, posterRevision func() uint64) {
	var targets []service.LibraryRow
	for _, relation := range relations {
		id := relation.DerivedImageID
		if source {
			id = relation.SourceImageID
		}
		if target, ok := lightboxAsset(scope.lightbox.repository, id); ok {
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 {
		return
	}
	lightboxInfoSection(label, len(targets), func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
			for _, target := range targets {
				d.renderLightboxLink(target, source, scope, paint, posterRevision)
			}
		})
	})
}

func (d *Desktop) renderLightboxLink(target service.LibraryRow, source bool, scope posterScope, paint *assetPosterPaint, posterRevision func() uint64) {
	size := float32(64)
	width := style.Width(size)
	border := style.RGBA(63, 63, 70, .8)
	if source {
		size = 40
		width = style.Width(style.Fill)
		border = style.RGB(39, 39, 42)
	}
	button := ui.ButtonBase().Key(target.ID).Style(width, style.Height(size), style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(8), style.NoShrink(true), style.Overflow(style.Clip), style.Radius(6), style.Background(lightboxSurface),
		style.BorderWidth(1), style.BorderColor(border), style.Hover(style.BorderColor(style.RGB(96, 165, 250)))).
		Label(target.FileName).FocusRingColor(style.RGBA(255, 255, 255, .6)).
		Children(func() {
			well := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).IgnoreInput(true)
			if !target.Missing {
				key := assetPosterKey(target)
				well.Draw(func(p *ui.Painter, bounds ui.Rect) { paint.add(key, bounds, p.Visible()) })
				well.Children(func() {
					ui.DynamicOn(func() *ui.Bitmap {
						posterRevision()
						if d.posterScopeCurrentOnUI(scope) {
							return scope.lightbox.relatedPosterBitmaps[key]
						}
						return nil
					}, func(bitmap *ui.Bitmap) {
						if bitmap != nil {
							ui.Image(bitmap).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
						}
					})
				})
			}
			if source {
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).IgnoreInput(true).Children(func() {
					ui.Text(target.FileName).Style(style.SingleLine(true), style.Ellipsis("…"), style.Width(style.Fill), style.FontSize(11), style.TextColor(lightboxWhite))
					ui.Text("Jump in Preview →").Style(style.FontSize(10), style.TextColor(lightboxWhite.Alpha(.65)))
				})
			}
		})
	lightboxTooltip(button, target.FileName, "")
	button.OnClick(func() {
		d.runOnUI(func() { d.jumpLightboxOnUI(target.ID) })
	})
}
