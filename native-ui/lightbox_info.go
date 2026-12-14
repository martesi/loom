package nativeui

import (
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
	d.deferUIEffect(d.lightboxPreview.setPosterDemand(posterScope{}, nil, nil))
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
	d.deferUIEffect(d.lightboxPreview.setPosterDemand(scope, keys, nil))
}

func (d *Desktop) renderLightboxInfo(asset service.LibraryRow, posterRevision func() uint64) {
	s := d.lightbox
	scope := posterScope{lightbox: s, slide: s.position.id}
	paint := &assetPosterPaint{}
	ui.Row().Style(style.Width(lightboxInfoWidth), style.NoShrink(true), style.MinHeight(0), style.Height(style.Fill), style.Background(lightboxInfoSurface)).
		Children(func() {
			ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(style.RGBA(255, 255, 255, .08)))
			ui.ScrollView().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Fill), style.Padding(24)).
				Role(ui.RoleRegion).Label("Image info").
				Draw(func(_ *ui.Painter, _ ui.Rect) { paint.len = 0 }).
				DrawOver(func(_ *ui.Painter, _ ui.Rect) {
					d.runOnUI(func() {
						d.setLightboxPosterDemandOnUI(scope, paint.keys[:paint.len])
					})
				}).
				Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(20)).Children(func() {
						ui.Text(asset.FileName).Style(style.FontSize(13), style.LineHeight(1.5), style.FontWeight(600), style.TextColor(lightboxWhite))
						if extendedWorkspace {
							prompt := asset.PromptText
							if prompt == "" {
								prompt = "No prompt attached"
							}
							lightboxInfoSection("Prompt", func() { lightboxInfoValue(prompt) })
						}
						// The original workspace does not populate the Lightbox tag list.
						lightboxInfoSection("Tags", func() {
							ui.Text("—").Style(style.FontSize(12), style.LineHeight(1.5), style.TextColor(style.RGBA(255, 255, 255, .4)))
						})
						d.renderLightboxRelations("Derived from", s.repository.relations.sources[asset.ID], true, scope, paint, posterRevision)
						d.renderLightboxRelations("Derived images", s.repository.relations.derived[asset.ID], false, scope, paint, posterRevision)
						placed := asset.Placed
						if d.page == canvasPage && s.repository.Canvas != nil {
							placed = modeCanvasContains(s.repository.Canvas, s.repository.Mode, asset.ID)
						}
						placement := "Library"
						if placed {
							placement = "Canvas"
						}
						lightboxInfoSection("Placement", func() { lightboxInfoValue(placement) })
					})
				})
		})
}

func lightboxInfoSection(label string, children func()) {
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
	lightboxInfoSection(label, func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
			for _, target := range targets {
				d.renderLightboxLink(target, scope, paint, posterRevision)
			}
		})
	})
}

func (d *Desktop) renderLightboxLink(target service.LibraryRow, scope posterScope, paint *assetPosterPaint, posterRevision func() uint64) {
	button := ui.ButtonBase().Key(target.ID).Style(style.Width(64), style.Height(64), style.NoShrink(true), style.Overflow(style.Clip), style.Radius(6), style.Background(lightboxSurface)).
		Label(target.FileName).FocusRingColor(style.RGBA(255, 255, 255, .6)).
		Children(func() {
			well := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).IgnoreInput(true)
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
		})
	button.Style(style.Hover(style.BorderWidth(2), style.BorderColor(style.RGBA(255, 255, 255, .4))))
	lightboxTooltip(button, target.FileName, "")
	button.OnClick(func() {
		d.runOnUI(func() { d.jumpLightboxOnUI(target.ID) })
	})
}
