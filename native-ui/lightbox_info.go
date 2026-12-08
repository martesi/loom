package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) renderLightboxInfo(c *ui.Context, asset service.LibraryRow) {
	s := d.lightbox
	ui.Scroll(c).Width(240).MinHeight(0).FillHeight().Padding(12).Role(ui.RoleRegion).Label("Image information").
		Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
				ui.Textf(c, "%d × %d", asset.Width, asset.Height)
				ui.Text(c, asset.FilePath).Wrap()
				ui.Text(c, "Tags: "+joinTags(asset.Tags)).Wrap()
				if asset.PromptText != "" {
					ui.Text(c, "Prompt").FontWeight(600)
					ui.Text(c, asset.PromptText).Wrap()
				}
				ui.Text(c, "Derived from").FontWeight(600)
				for _, relation := range s.repository.relations.sources[asset.ID] {
					d.renderLightboxLink(c.Key("source"), relation.SourceImageID)
				}
				ui.Text(c, "Derived images").FontWeight(600)
				for _, relation := range s.repository.relations.derived[asset.ID] {
					d.renderLightboxLink(c.Key("derived"), relation.DerivedImageID)
				}
			})
		})
}

func (d *Desktop) renderLightboxLink(c *ui.Context, id int64) {
	if target, ok := lightboxAsset(d.lightbox.repository, id); ok &&
		ui.Button(c.Key(id), target.FileName).FillWidth().Clicked() {
		d.jumpLightboxOnUI(id)
	}
}
