package nativeui

import (
	s "github.com/egoist/mygo/style"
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

func (d *Desktop) renderPinnedCanvasInspector(inspector func() *desktopInspectorSnapshot) {
	c := ui.Current()
	label := "Inspector drawer"
	if d.canvasDrawers.inspectorPinned {
		label = "Pinned Inspector"
	}
	theme := c.Theme()
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	panel := ui.Column().Key("pinned-inspector").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(10), s.Gap(8), s.Overflow(s.Clip)).
		Role(ui.RoleRegion).Label(label).Focusable().Ref(&d.canvasDrawers.inspectorHandle)
	if d.canvasDrawers.focus == inspectorDrawerFocus {
		d.canvasDrawers.focus = noCanvasDrawerFocus
		panel.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}
	panel.Children(func() {
		d.renderCanvasDrawerHeader(true)
		d.renderCanvasInspectorBody(func() {
			ui.DynamicOn(inspector, func(snapshot *desktopInspectorSnapshot) {
				d.renderPinnedCanvasInspectorContent(snapshot, theme)
			})
		})
	})
}

func (d *Desktop) renderPinnedCanvasInspectorContent(snapshot *desktopInspectorSnapshot, theme *ui.Theme) {
	state := snapshot.owner
	if len(snapshot.edges) > 0 {
		d.renderCanvasInspectorRelationships(0, snapshot.edges)
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if state == nil || !state.docked {
		if snapshot.assetCount > 0 {
			ui.Textf("%d assets selected", snapshot.assetCount).Style(s.FontWeight(600))
			ui.Text("Selection unavailable").Role(ui.RoleStatus).Style(s.TextColor(s.Palette.TextMuted))
			d.renderCanvasInspectorAssetState(nil)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Gap(6), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			ui.Text("No Selection").Role(ui.RoleHeading).Style(s.FontWeight(600))
			ui.Text("Select an asset to inspect.").Style(s.TextColor(s.Palette.TextMuted))
			ui.Text("Select an image or relationship on the Canvas or in Assets to view metadata and links.").
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Text("Mod+A · Select all on active surface").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			ui.Text("@ · Search assets in palette").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(state.records) == 0 && state.busy {
		ui.Text("Loading selection…").Role(ui.RoleStatus).Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	var selected int64
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(state.scope.ids) == 1 && len(state.records) == 1 {
		image := state.records[0].image
		selected = image.ID
		d.renderCanvasInspectorImage(image, theme)
		if !state.scope.drawer {
			ui.Text("Ctrl/Cmd-drag this image onto another image to create a relationship.").
				Style(s.Padding(5), s.Radius(4), s.Background(s.Palette.Background), s.TextColor(s.Palette.TextMuted), s.FontSize(11))
		}
	} else {
		ui.Textf("%d assets selected", len(state.scope.ids)).Style(s.FontWeight(600))
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if state.busy {
		ui.Text("Working…").Role(ui.RoleStatus)
	} else if state.message != "" {
		ui.Text(state.message).Role(ui.RoleStatus)
	}
	if len(state.records) > 0 {
		d.renderCanvasInspectorFile(state)
		d.renderInspectorTags(state)
		d.renderInspectorPrompt(state)
		d.renderCanvasInspectorAssetState(state)
	}
	if selected > 0 {
		d.renderCanvasInspectorRelationships(selected, nil)
	}
}

func (d *Desktop) renderCanvasInspectorBody(content func()) {
	ui.ScrollView().Key("canvas-inspector-body").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(0, 5)).TrackScroll(d.canvasRelScroll).
		Role(ui.RoleRegion).Label("Inspector details").Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(content)
	})
}

func (d *Desktop) renderCanvasInspectorImage(image service.ImageInfo, theme *ui.Theme) {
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
		// TODO(mygo 1.0): .Background(theme.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		preview := ui.Box().Style(s.Width(s.Fill), s.MaxHeight(256), s.Overflow(s.Clip), s.Background(theme.Background)).
			Role(ui.RoleImage).Label(image.FileName)
		if image.Width > 0 && image.Height > 0 {
			// TODO(mygo 1.0): .AspectRatio is an attribute now: put s.AspectRatio(…) in the element's Style, given a signal or a function of the state
			preview.Style(s.AspectRatio(float32(image.Width) / float32(image.Height)))
		} else {
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			preview.Style(s.Height(150))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if bitmap := d.canvasPosterOnUI(posterKey(image)); bitmap != nil {
			preview.Children(func() { ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)) })
		}
	}
	ui.Text(image.FileName).Style(s.FontWeight(600), s.SingleLine(true)).TruncateMiddle()
	// TODO(mygo 1.0): .TextColor(theme.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Textf("%d × %d · %s", image.Width, image.Height, status).Style(s.FontSize(11), s.TextColor(theme.TextMuted))
}
