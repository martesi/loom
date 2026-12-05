package nativeui

import "github.com/egoist/mygo/ui"

// AssetContextMenu builds injected asset commands for an element's PopoverMenu.
// MyGo owns opening, keyboard access, focus, dismissal, and themed rendering.
func AssetContextMenu(actions []ContextMenuAction) func(*ui.Menu) {
	return buildContextMenu(actions)
}
