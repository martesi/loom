package nativeui

import (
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
	ui.Scroll(c).Width(240).MinHeight(0).FillHeight().Padding(12).Role(ui.RoleRegion).Label("Image information").
		Draw(func(_ *ui.Painter, _ ui.Rect) { paint.len = 0 }).
		DrawOver(func(_ *ui.Painter, _ ui.Rect) {
			d.runOnUI(func() {
				if d.posterScopeCurrentOnUI(scope) {
					d.setPosterScopeOnUI(scope, paint.keys[:paint.len])
				}
			})
		}).
		Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
				ui.Textf(c, "%d × %d", asset.Width, asset.Height)
				ui.Text(c, asset.FilePath).Wrap()
				ui.Text(c, "Tags: "+joinTags(asset.Tags)).Wrap()
				if asset.PromptText != "" {
					ui.Text(c, "Prompt").FontWeight(600)
					ui.Text(c, asset.PromptText).Wrap()
				}
				placed := asset.Placed
				if d.page == canvasPage && s.repository.Canvas != nil {
					placed = modeCanvasContains(s.repository.Canvas, s.repository.Mode, asset.ID)
				}
				placement := "Library"
				if placed {
					placement = "Canvas"
				}
				ui.Text(c, "Placement: "+placement)
				ui.Text(c, "Derived from").FontWeight(600)
				for _, relation := range s.repository.relations.sources[asset.ID] {
					d.renderLightboxLink(c.Key("source"), relation.SourceImageID, scope, paint)
				}
				ui.Text(c, "Derived images").FontWeight(600)
				for _, relation := range s.repository.relations.derived[asset.ID] {
					d.renderLightboxLink(c.Key("derived"), relation.DerivedImageID, scope, paint)
				}
			})
		})
}

func (d *Desktop) renderLightboxLink(c *ui.Context, id int64, scope posterScope, paint *assetPosterPaint) {
	target, ok := lightboxAsset(scope.lightbox.repository, id)
	if !ok {
		return
	}
	theme := c.Theme()
	c = c.Key(id)
	button := ui.ButtonBase(c).FillWidth().Padding(theme.Space(1)).Radius(4).
		Background(theme.Surface).Border(1, theme.Border).Label(target.FileName).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(theme.Space(2)).Children(func() {
				well := ui.Box(c).Size(44, 38).Shrink(0).Background(theme.Background).Clip().Radius(4)
				if !target.Missing {
					key := assetPosterKey(target)
					well.Draw(func(p *ui.Painter, bounds ui.Rect) { paint.add(key, bounds, p.Visible()) })
					if d.posterSource == scope {
						if poster := d.canvasPosterBitmaps[key]; poster != nil {
							well.Children(func() { ui.Image(c, poster).Fill().Fit(ui.Cover) })
						}
					}
				}
				ui.Text(c, target.FileName).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			})
		})
	if button.Clicked() {
		d.jumpLightboxOnUI(id)
	}
}
