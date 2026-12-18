package nativeui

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
