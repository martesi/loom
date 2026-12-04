package nativeui

import "github.com/egoist/mygo/ui"

// CanvasContextMenu builds injected pane, asset, or selection commands for an
// element's PopoverMenu. Callers choose the applicable actions and state.
func CanvasContextMenu(actions []ContextMenuAction) func(*ui.Menu) {
	return buildContextMenu(actions)
}
