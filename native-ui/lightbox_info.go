package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) toggleLightboxInfoOnUI(s *lightboxState) {
	if s != d.lightbox {
		return
	}
	s.info = !s.info
	d.lightboxInfoOpen = s.info
	if !s.info && d.posterSource.lightbox == s {
		d.clearPostersOnUI()
	}
}

func (d *Desktop) renderLightboxInfo(c *ui.Context, asset service.LibraryRow) {
	s := d.lightbox
	scope := posterScope{lightbox: s, slide: s.position.id}
	paint := &assetPosterPaint{}
	ui.Row(c).Width(lightboxInfoWidth).Shrink(0).MinHeight(0).FillHeight().Background(lightboxInfoSurface).
		Children(func() {
			ui.Box(c).Width(1).FillHeight().Background(ui.RGBA(255, 255, 255, .08))
			ui.Scroll(c).Grow(1).MinWidth(0).MinHeight(0).FillHeight().Padding(24).
				Role(ui.RoleRegion).Label("Image info").
				Draw(func(_ *ui.Painter, _ ui.Rect) { paint.len = 0 }).
				DrawOver(func(_ *ui.Painter, _ ui.Rect) {
					d.runOnUI(func() {
						if d.posterScopeCurrentOnUI(scope) {
							d.setPosterScopeOnUI(scope, paint.keys[:paint.len])
						}
					})
				}).
				Children(func() {
					ui.Column(c).FillWidth().MinWidth(0).Gap(20).Children(func() {
						ui.Text(c, asset.FileName).Wrap().FontSize(13).LineHeight(1.5).FontWeight(600).TextColor(lightboxWhite)
						prompt := asset.PromptText
						if prompt == "" {
							prompt = "No prompt attached"
						}
						lightboxInfoSection(c, "Prompt", func() { lightboxInfoValue(c, prompt) })
						// The original workspace does not populate the Lightbox tag list.
						lightboxInfoSection(c, "Tags", func() {
							ui.Text(c, "—").FontSize(12).LineHeight(1.5).TextColor(ui.RGBA(255, 255, 255, .4))
						})
						d.renderLightboxRelations(c, "Derived from", s.repository.relations.sources[asset.ID], true, scope, paint)
						d.renderLightboxRelations(c, "Derived images", s.repository.relations.derived[asset.ID], false, scope, paint)
						placed := asset.Placed
						if d.page == canvasPage && s.repository.Canvas != nil {
							placed = modeCanvasContains(s.repository.Canvas, s.repository.Mode, asset.ID)
						}
						placement := "Library"
						if placed {
							placement = "Canvas"
						}
						lightboxInfoSection(c, "Placement", func() { lightboxInfoValue(c, placement) })
					})
				})
		})
}

func lightboxInfoSection(c *ui.Context, label string, children func()) {
	ui.Column(c.Key(label)).FillWidth().Gap(8).Children(func() {
		ui.Text(c, strings.ToUpper(label)).Role(ui.RoleHeading).Label(label).FontSize(11).LineHeight(1.5).FontWeight(650).
			TextColor(ui.RGBA(255, 255, 255, .45))
		children()
	})
}

func lightboxInfoValue(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().Wrap().FontSize(12).LineHeight(1.6).TextColor(ui.RGBA(255, 255, 255, .85))
}

func (d *Desktop) renderLightboxRelations(c *ui.Context, label string, relations []service.RelationshipInfo, source bool, scope posterScope, paint *assetPosterPaint) {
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
	lightboxInfoSection(c, label, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			for _, target := range targets {
				d.renderLightboxLink(c, target, scope, paint)
			}
		})
	})
}

func (d *Desktop) renderLightboxLink(c *ui.Context, target service.LibraryRow, scope posterScope, paint *assetPosterPaint) {
	c = c.Key(target.ID)
	button := ui.ButtonBase(c).Size(64, 64).Shrink(0).Clip().Radius(6).Background(lightboxSurface).
		Label(target.FileName).FocusRingColor(ui.RGBA(255, 255, 255, .6)).
		Children(func() {
			well := ui.Box(c).Fill().IgnoreInput(true)
			if !target.Missing {
				key := assetPosterKey(target)
				well.Draw(func(p *ui.Painter, bounds ui.Rect) { paint.add(key, bounds, p.Visible()) })
				if d.posterSource == scope {
					if poster := d.canvasPosterBitmaps[key]; poster != nil {
						well.Children(func() { ui.Image(c, poster).Fill().Fit(ui.Cover) })
					}
				}
			}
		})
	if button.Hovered() {
		button.Border(2, ui.RGBA(255, 255, 255, .4))
	}
	lightboxTooltip(c, button, target.FileName, "")
	if button.Clicked() {
		d.jumpLightboxOnUI(target.ID)
	}
}
