package nativeui

func viewPaletteCatalog() []CommandAction {
	return []CommandAction{
		{ID: "fit-all", Label: "Fit all", Description: "Frame every placed item in the Canvas", Category: "Canvas view", Aliases: []string{"zoom extents", "frame canvas"}, Shortcut: "Shift+1", Context: "Canvas"},
		{ID: "fit-selection", Label: "Fit selection", Description: "Frame the selected Canvas items", Category: "Canvas view", Aliases: []string{"zoom to selection", "selection bounds"}, Shortcut: "Shift+2", Context: "Canvas selection"},
		{ID: "reset-zoom", Label: "Reset zoom to 100%", Description: "Set Canvas zoom to its original scale", Category: "Canvas view", Aliases: []string{"actual size", "zoom reset"}, Shortcut: "Mod+0", Context: "Canvas"},
		{ID: "zoom-in", Label: "Zoom in", Description: "Increase Canvas zoom", Category: "Canvas view", Aliases: []string{"magnify"}, Shortcut: "Mod+=", Context: "Canvas"},
		{ID: "zoom-out", Label: "Zoom out", Description: "Decrease Canvas zoom", Category: "Canvas view", Aliases: []string{"shrink"}, Shortcut: "Mod+-", Context: "Canvas"},
		{ID: "auto-arrange-active", Label: "Auto-arrange Canvas", Description: "Reposition all placed items using their relationships", Category: "Canvas view", Aliases: []string{"layout", "tidy all"}, Shortcut: "Shift+A", Context: "Canvas", Customizable: true},
		{ID: "auto-arrange-selection", Label: "Auto-arrange selection", Description: "Reposition selected items as a connected subgraph", Category: "Canvas view", Aliases: []string{"arrange subgraph", "tidy selection"}, Context: "Canvas selection"},
	}
}
