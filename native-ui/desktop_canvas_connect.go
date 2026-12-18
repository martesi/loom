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
	anchorName string
}

func pendingCanvasLink(tool canvasConnectTool) bool {
	return tool == connectCanvasDerivative || tool == connectCanvasSource
}

type canvasLinkPreference struct {
	generation uint64
	direction  canvasConnectTool
}

type canvasLinkFocusTarget uint8

const (
	noCanvasLinkFocus canvasLinkFocusTarget = iota
	canvasLinkTriggerFocus
	canvasLinkDestinationFocus
	canvasLinkSourceFocus
)

func (d *Desktop) takeCanvasLinkFocusOnUI(target canvasLinkFocusTarget) bool {
	if d.canvasLinkFocusRequest != target {
		return false
	}
	d.canvasLinkFocusRequest = noCanvasLinkFocus
	return true
}

func (d *Desktop) toggleCanvasLinkControlOnUI() {
	if pendingCanvasLink(d.currentCanvasConnectOnUI().tool) {
		d.cancelCanvasLinkOnUI()
		return
	}
	direction := connectCanvasDerivative
	if p := d.canvasLinkPreference; p.generation == d.generation && pendingCanvasLink(p.direction) {
		direction = p.direction
	}
	d.startCanvasConnectOnUI(direction)
	if pendingCanvasLink(d.canvasConnect.tool) {
		d.canvasLinkFocusRequest = canvasLinkTriggerFocus
	}
}

const (
	pendingLinkFailureScope = "pending-link-target"
	pendingLinkFailureTitle = "Link relationship failed"
)

func (d *Desktop) setCanvasLinkDirectionOnUI(tool canvasConnectTool) {
	if !pendingCanvasLink(tool) || !pendingCanvasLink(d.currentCanvasConnectOnUI().tool) || d.canvasConnect.tool == tool {
		return
	}
	d.clearWorkspaceActionFailureOnUI(pendingLinkFailureTitle, pendingLinkFailureScope)
	d.canvasConnect.tool = tool
	d.canvasLinkPreference.direction = tool
	d.canvasLinkFocusRequest = canvasLinkDestinationFocus
	if tool == connectCanvasSource {
		d.canvasLinkFocusRequest = canvasLinkSourceFocus
	}
}

func (d *Desktop) cancelCanvasLinkOnUI() {
	tool := d.currentCanvasConnectOnUI().tool
	d.canvasConnect = canvasConnectState{}
	d.clearWorkspaceActionFailureOnUI(pendingLinkFailureTitle, pendingLinkFailureScope)
	if pendingCanvasLink(tool) && !d.focusCanvas {
		d.canvasLinkFocusRequest = canvasLinkTriggerFocus
	} else {
		d.canvasHost.Focus()
	}
}

func (d *Desktop) currentCanvasConnectOnUI() canvasConnectState {
	s := d.canvasConnect
	if s.tool != noCanvasConnect &&
		(d.closed || d.loading || d.page != canvasPage || d.workspace != s.workspace || d.generation != s.generation ||
			d.currentCanvasMode() != string(workspaceToolbarEdit) || d.modeCommandID != 0 ||
			s.tool != connectCanvasReverse && (s.anchor != d.selectedID || len(d.selectedCanvasIDs) != 0 || len(d.selectedCanvasEdges) != 0)) {
		d.canvasConnect = canvasConnectState{}
		d.canvasLinkFocusRequest = noCanvasLinkFocus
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
	var anchorName string
	if anchor != 0 {
		for _, image := range scope.canvas.Images {
			if image.ID == anchor {
				anchorName = image.FileName
				break
			}
		}
	}
	d.canvasLinkFocusRequest = noCanvasLinkFocus
	if pendingCanvasLink(tool) {
		d.canvasLinkPreference = canvasLinkPreference{generation: scope.generation, direction: tool}
	}
	d.canvasConnect = canvasConnectState{tool: tool, workspace: scope.workspace, generation: scope.generation, anchor: anchor, anchorName: anchorName}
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
	// Once a real target has been admitted, the transaction owns the edit.
	// Don't advertise Cancel for a write that can no longer be withdrawn.
	// Invalid target clicks never queue a command and leave the popover armed.
	if pendingCanvasLink(state.tool) && d.arrangeCommandID != 0 {
		d.canvasConnect = canvasConnectState{}
		if !d.focusCanvas {
			d.canvasLinkFocusRequest = canvasLinkTriggerFocus
		}
	}
	return true
}

func (d *Desktop) installCanvasConnectShortcuts() {
	c := ui.Current()
	canUse := func() bool {
		return !c.ShortcutRepeated() && !c.FocusTakesText() && d.canSelectActiveSurfaceOnUI() &&
			d.canvasPointerScopeOnUI().workspace != nil
	}
	ui.Shortcut(0, ui.KeyEscape, func() {
		d.runOnUI(func() {
			if !canUse() {
				return
			}
			if d.currentCanvasConnectOnUI().tool != noCanvasConnect {
				d.cancelCanvasLinkOnUI()
				return
			}
			if !d.closeTemporaryCanvasDrawerOnUI() && d.hasActiveCanvasWorkspaceSelectionOnUI() {
				d.clearActiveCanvasWorkspaceSelectionOnUI()
			}
		})
	})
	for _, binding := range []struct {
		key  ui.Key
		tool canvasConnectTool
	}{{ui.KeyD, connectCanvasDerivative}, {ui.KeyS, connectCanvasSource}, {ui.KeyR, connectCanvasReverse}} {
		ui.Shortcut(0, binding.key, func() {
			d.runOnUI(func() {
				if canUse() && (d.canvasHost.Focused() || d.canvasCardFocus.Focused() || d.canvasEdgeFocus.handle.Focused()) {
					d.startCanvasConnectOnUI(binding.tool)
				}
			})
		})
	}
}

func (d *Desktop) renderCanvasConnectTools() {
	var message string
	tool := d.currentCanvasConnectOnUI().tool
	if pendingCanvasLink(tool) && !d.focusCanvas {
		return // the dock owns Popover C in the normal Canvas
	}
	switch tool {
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
			ui.Button("Exit · Esc").OnClick(func() {
				d.runOnUI(func() {
					d.cancelCanvasLinkOnUI()
				})
			})
		})
	})
}
