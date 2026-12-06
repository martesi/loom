package nativeui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// ContextMenuAction is a command supplied by the workspace owner. Every action
// needs a unique, non-empty ID. Group names create separators; Enabled and
// Dangerous preserve the action's menu state.
type ContextMenuAction struct {
	ID        string
	Label     string
	Group     string
	Enabled   bool
	Dangerous bool
	Run       func()
}

func buildContextMenu(actions []ContextMenuAction) func(*ui.Menu) {
	// The action has only scalar fields and a callback function value. Copy the
	// slice before validation so later caller mutations cannot change menu IDs,
	// presentation, availability, or which callback a selected ID invokes.
	snapshot := append([]ContextMenuAction(nil), actions...)
	validateContextMenuActions(snapshot)
	return func(menu *ui.Menu) {
		previousGroup := ""
		first := true
		for _, action := range snapshot {
			if !first && action.Group != previousGroup {
				menu.Separator()
			}
			item := menu.Item(action.Label).ID(action.ID).Disabled(!action.Enabled)
			if action.Dangerous {
				item.Danger()
			}
			if item.Chosen() && action.Enabled && action.Run != nil {
				action.Run()
			}
			previousGroup = action.Group
			first = false
		}
	}
}

func validateContextMenuActions(actions []ContextMenuAction) {
	seen := make(map[string]struct{}, len(actions))
	for index, action := range actions {
		if strings.TrimSpace(action.ID) == "" {
			panic(fmt.Sprintf("nativeui: context menu action at index %d has an empty ID", index))
		}
		if _, exists := seen[action.ID]; exists {
			panic(fmt.Sprintf("nativeui: context menu action ID %q is duplicated at index %d", action.ID, index))
		}
		seen[action.ID] = struct{}{}
	}
}
