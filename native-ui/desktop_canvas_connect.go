package nativeui

import "github.com/egoist/mygo/ui"

type canvasConnectTool uint8

const (
	noCanvasConnect canvasConnectTool = iota
	connectCanvasDerivative
	connectCanvasSource
	connectCanvasReverse
)

type canvasConnectState struct {
	tool       canvasConnectTool
	workspace  *WorkspaceData
	generation uint64
	anchor     int64
}

func (d *Desktop) currentCanvasConnectOnUI() canvasConnectState {
	s := d.canvasConnect
	if s.tool != noCanvasConnect &&
		(d.closed || d.loading || d.page != canvasPage || d.workspace != s.workspace || d.generation != s.generation ||
			d.currentCanvasMode() != string(workspaceToolbarEdit) || d.modeCommandID != 0 ||
			s.tool != connectCanvasReverse && (s.anchor != d.selectedID || len(d.selectedCanvasIDs) != 0 || len(d.selectedCanvasEdges) != 0)) {
		d.canvasConnect = canvasConnectState{}
	}
	return d.canvasConnect
}

func (d *Desktop) canvasConnectAnchorOnUI(scope canvasPointerScope) int64 {
	if d.selectedID > 0 && len(d.selectedCanvasIDs) == 0 && len(d.selectedCanvasEdges) == 0 &&
		modeCanvasContains(scope.canvas, scope.mode, d.selectedID) {
		return d.selectedID
	}
	return 0
}

func (d *Desktop) startCanvasConnectOnUI(c *ui.Context, tool canvasConnectTool) {
	scope := d.canvasPointerScopeOnUI()
	if !d.canEditCanvasRelationshipsOnUI(scope) || d.canvasContextMenu != nil || d.canvasPointer.scope.workspace != nil {
		return
	}
	anchor := d.canvasConnectAnchorOnUI(scope)
	if tool != connectCanvasReverse && anchor == 0 {
		return
	}
	d.canvasConnect = canvasConnectState{tool: tool, workspace: scope.workspace, generation: scope.generation, anchor: anchor}
	d.canvasHost.Focus(c)
}

// The tool changes only input routing. Both pointer and keyboard commits
// reuse the guarded, undoable relationship transaction.
func (d *Desktop) completeCanvasConnectOnUI(scope canvasPointerScope, id int64, edge bool) bool {
	state := d.currentCanvasConnectOnUI()
	if id <= 0 || state.tool == noCanvasConnect || edge != (state.tool == connectCanvasReverse) ||
		scope != d.canvasPointerScopeOnUI() || d.canvasContextMenu != nil {
		return false
	}
	if !d.canEditCanvasRelationshipsOnUI(scope) {
		return true
	}
	switch state.tool {
	case connectCanvasReverse:
		if _, found := canvasRelationship(scope.canvas, id); found {
			d.queueCanvasEditOnUI(canvasEditRequest{
				relationship: reverseCanvasRelationship, edgeIDs: []int64{id}, revision: scope.canvas.Layout.Revision,
			})
		}
	case connectCanvasDerivative:
		d.queueCanvasLinkOnUI(scope, state.anchor, id)
	case connectCanvasSource:
		d.queueCanvasLinkOnUI(scope, id, state.anchor)
	}
	return true
}

func (d *Desktop) installCanvasConnectShortcuts(c *ui.Context) bool {
	active := d.currentCanvasConnectOnUI().tool != noCanvasConnect
	canUse := func() bool {
		return d.canvasPointerScopeOnUI().workspace != nil && d.canvasContextMenu == nil && !c.FocusTakesText()
	}
	if !canUse() {
		return active
	}
	if active {
		c.OnWindowShortcut(0, ui.KeyEscape, func() {
			d.runOnUI(func() {
				if canUse() && !c.ShortcutRepeated() {
					d.canvasConnect = canvasConnectState{}
				}
			})
		})
	}
	if !d.canvasHost.Focused(c) && !d.canvasCardFocus.Focused(c) && !d.canvasEdgeFocus.handle.Focused(c) {
		return active
	}
	for _, binding := range []struct {
		key  ui.Key
		tool canvasConnectTool
	}{{ui.KeyD, connectCanvasDerivative}, {ui.KeyS, connectCanvasSource}, {ui.KeyR, connectCanvasReverse}} {
		c.OnWindowShortcut(0, binding.key, func() {
			d.runOnUI(func() {
				if canUse() && !c.ShortcutRepeated() {
					d.startCanvasConnectOnUI(c, binding.tool)
				}
			})
		})
	}
	return active
}

func (d *Desktop) renderCanvasConnectTools(c *ui.Context) {
	scope := d.canvasPointerScopeOnUI()
	tool := d.currentCanvasConnectOnUI().tool
	ready := d.canEditCanvasRelationshipsOnUI(scope)
	if d.currentCanvasMode() != string(workspaceToolbarEdit) {
		return
	}
	var message string
	switch tool {
	case connectCanvasDerivative:
		message = "Choose a derivative for the selected image."
	case connectCanvasSource:
		message = "Choose a source for the selected image."
	case connectCanvasReverse:
		message = "Choose a relationship to reverse."
	}
	if d.focusCanvas && tool == noCanvasConnect {
		return
	}
	// An overlay keeps the viewport size stable when switching modes.
	overlay := ui.Column(c.Key("canvas-connect-overlay")).Absolute().Padding(8).Gap(6).
		Background(c.Theme().Surface)
	if d.focusCanvas {
		overlay.Top(8).Left(8)
	} else {
		overlay.Right(canvasInspectorDrawerWidth + 8).Bottom(8)
	}
	overlay.Children(func() {
		if tool != noCanvasConnect {
			ui.Row(c.Key("canvas-connect-status")).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, message).MaxWidth(180)
				if ui.Button(c, "Exit").Label("Exit connection tool").Clicked() {
					d.canvasConnect = canvasConnectState{}
					d.canvasHost.Focus(c)
				}
			})
		}
		if d.focusCanvas {
			return
		}
		ui.Row(c.Key("canvas-connect-tools")).Gap(6).AlignItems(ui.Center).
			Role(ui.RoleToolbar).Label("Canvas connection tools").Children(func() {
			choose := func(text, label string, value canvasConnectTool) {
				if ui.Button(c, text).Label(label).Checked(tool == value).Disabled(!ready).Clicked() {
					d.startCanvasConnectOnUI(c, value)
				}
			}
			if d.canvasConnectAnchorOnUI(scope) != 0 {
				choose("Derivative", "Connect derivative", connectCanvasDerivative)
				choose("Source", "Connect source", connectCanvasSource)
			}
			choose("Reverse", "Pick relationship to reverse", connectCanvasReverse)
		})
	})
}
