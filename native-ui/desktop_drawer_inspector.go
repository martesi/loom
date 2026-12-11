package nativeui

import (
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) canvasInspectorPosterKeyOnUI() canvasPosterKey {
	state := d.inspector
	if !d.canvasDrawers.inspectorVisible || d.focusCanvas || state == nil || !state.docked ||
		len(state.scope.ids) != 1 || len(state.records) != 1 || !d.inspectorScopeCurrentOnUI(state.scope) {
		return canvasPosterKey{}
	}
	image := state.records[0].image
	if image.Missing || image.Trashed {
		return canvasPosterKey{}
	}
	return posterKey(image)
}

func (d *Desktop) renderPinnedCanvasInspector(c *ui.Context, selectedEdges []int64) {
	label := "Inspector drawer"
	if d.canvasDrawers.inspectorPinned {
		label = "Pinned Inspector"
	}
	theme := c.Theme()
	ui.Column(c.Key("pinned-inspector")).FillWidth().Grow(1).MinHeight(0).Padding(10).Gap(8).Clip().
		Role(ui.RoleRegion).Label(label).Focusable().Bind(&d.canvasDrawers.inspectorHandle).Children(func() {
		d.renderCanvasDrawerHeader(c, true)
		state := d.inspector
		if !d.inspectorUsesAssetsSelectionOnUI() && len(selectedEdges) > 0 {
			d.renderCanvasInspectorBody(c, func() { d.renderCanvasInspectorRelationships(c, 0, selectedEdges) })
			return
		}
		if state == nil || !state.docked {
			if d.inspectorUsesAssetsSelectionOnUI() && len(d.canvasDrawers.assetsSelection) > 0 {
				d.renderCanvasInspectorBody(c, func() {
					ui.Textf(c, "%d assets selected", len(d.canvasDrawers.assetsSelection)).FontWeight(650)
					ui.Text(c, "Selection unavailable").Wrap().Role(ui.RoleStatus).TextColor(theme.TextMuted)
					d.renderCanvasInspectorAssetState(c, nil)
				})
				return
			}
			ui.Column(c).Fill().Padding(12).Gap(6).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "No Selection").Role(ui.RoleHeading).FontWeight(650)
				ui.Text(c, "Select an asset to inspect.").TextColor(theme.TextMuted)
				ui.Text(c, "Select an image or relationship on the Canvas or in Assets to view metadata and links.").
					FontSize(11).TextColor(theme.TextMuted).Wrap()
				ui.Text(c, "Mod+A · Select all on active surface").FontSize(10).TextColor(theme.TextMuted)
				ui.Text(c, "@ · Search assets in palette").FontSize(10).TextColor(theme.TextMuted)
			})
			return
		}
		d.renderCanvasInspectorBody(c, func() {
			if len(state.records) == 0 && state.busy {
				ui.Text(c, "Loading selection…").Role(ui.RoleStatus).TextColor(theme.TextMuted)
				return
			}
			var selected int64
			if len(state.scope.ids) == 1 && len(state.records) == 1 {
				image := state.records[0].image
				selected = image.ID
				d.renderCanvasInspectorImage(c, image, theme)
				if !state.scope.drawer {
					ui.Text(c, "Ctrl/Cmd-drag this image onto another image to create a relationship.").
						Padding(5).Radius(4).Background(theme.Background).TextColor(theme.TextMuted).FontSize(11).Wrap()
				}
			} else {
				ui.Textf(c, "%d assets selected", len(state.scope.ids)).FontWeight(650)
			}
			if state.busy {
				ui.Text(c, "Working…").Role(ui.RoleStatus)
			} else if state.message != "" {
				ui.Text(c, state.message).Role(ui.RoleStatus).Wrap()
			}
			if len(state.records) > 0 {
				d.renderCanvasInspectorFile(c, state)
				d.renderInspectorTags(c, state)
				d.renderInspectorPrompt(c, state)
				d.renderCanvasInspectorAssetState(c, state)
			}
			if selected > 0 {
				d.renderCanvasInspectorRelationships(c, selected, nil)
			}
		})
	})
}

func (d *Desktop) renderCanvasInspectorBody(c *ui.Context, content func()) {
	ui.Scroll(c.Key("canvas-inspector-body")).FillWidth().Grow(1).MinHeight(0).Padding(0, 5).TrackScroll(&d.canvasRelScroll).
		Role(ui.RoleRegion).Label("Inspector details").Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(content)
	})
}

func (d *Desktop) renderCanvasInspectorImage(c *ui.Context, image service.ImageInfo, theme *ui.Theme) {
	status := "Unplaced"
	switch {
	case image.Missing:
		status = "Missing"
	case image.Trashed:
		status = "Trashed"
	case image.Placed:
		status = "Placed"
	}
	if !image.Missing && !image.Trashed {
		preview := ui.Box(c).FillWidth().MaxHeight(256).Clip().Background(theme.Background).
			Role(ui.RoleImage).Label(image.FileName)
		if image.Width > 0 && image.Height > 0 {
			preview.AspectRatio(float32(image.Width) / float32(image.Height))
		} else {
			preview.Height(150)
		}
		if bitmap := d.canvasPosterOnUI(posterKey(image)); bitmap != nil {
			preview.Children(func() { ui.Image(c, bitmap).Fill().Fit(ui.Contain) })
		}
	}
	ui.Text(c, image.FileName).FontWeight(650).SingleLine().TruncateMiddle()
	ui.Textf(c, "%d × %d · %s", image.Width, image.Height, status).FontSize(11).TextColor(theme.TextMuted)
}
