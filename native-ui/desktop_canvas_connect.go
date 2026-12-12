package nativeui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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

func (d *Desktop) startCanvasConnectOnUI(tool canvasConnectTool) {
	scope := d.canvasPointerScopeOnUI()
	if !d.canEditCanvasRelationshipsOnUI(scope) || d.canvasContextMenu != nil || d.canvasPointer.scope.workspace != nil {
		return
	}
	anchor := d.canvasConnectAnchorOnUI(scope)
	if tool != connectCanvasReverse && anchor == 0 {
		return
	}
	d.canvasConnect = canvasConnectState{tool: tool, workspace: scope.workspace, generation: scope.generation, anchor: anchor}
	d.canvasHost.Focus()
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

func (d *Desktop) installCanvasConnectShortcuts() bool {
	c := ui.Current()
	active := d.currentCanvasConnectOnUI().tool != noCanvasConnect
	canUse := func() bool {
		return d.canvasPointerScopeOnUI().workspace != nil && d.canvasContextMenu == nil && !c.FocusTakesText()
	}
	if !canUse() {
		return active
	}
	if active {
		// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
		ui.Shortcut(0, ui.KeyEscape, func() {
			d.runOnUI(func() {
				if canUse() && !c.ShortcutRepeated() {
					d.canvasConnect = canvasConnectState{}
				}
			})
		})
	}
	if !d.canvasHost.Focused() && !d.canvasCardFocus.Focused() && !d.canvasEdgeFocus.handle.Focused() {
		return active
	}
	for _, binding := range []struct {
		key  ui.Key
		tool canvasConnectTool
	}{{ui.KeyD, connectCanvasDerivative}, {ui.KeyS, connectCanvasSource}, {ui.KeyR, connectCanvasReverse}} {
		ui.Shortcut(0, binding.key, func() {
			d.runOnUI(func() {
				if canUse() && !c.ShortcutRepeated() {
					d.startCanvasConnectOnUI(binding.tool)
				}
			})
		})
	}
	return active
}

func (d *Desktop) renderCanvasConnectTools() {
	var message string
	switch d.currentCanvasConnectOnUI().tool {
	case connectCanvasDerivative:
		message = "Connect source → derivative"
	case connectCanvasSource:
		message = "Connect source ← selected image"
	case connectCanvasReverse:
		message = "Click a relationship to reverse it"
	default:
		return
	}

	ui.Row().Key("canvas-connect-overlay").Style(style.Position(style.Absolute), style.Left(12), style.Right(12), style.Top(56), style.Justify(style.Center)).PassThrough(true).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(12), style.Padding(8), style.Radius(6), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.
			Border)).Role(ui.RoleStatus).Children(func() {
			ui.Text(message).Style(style.FontSize(12))
			// TODO(mygo 1.0): this handler changes d.canvasConnect, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button("Exit · Esc").OnClick(func() {
				d.canvasConnect = canvasConnectState{}
				d.canvasHost.Focus()
			})
		})
	})
}
