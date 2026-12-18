package nativeui

func workspacePaletteCatalog() []CommandAction {
	return []CommandAction{
		{ID: "open-assets", Label: "Open Assets", Description: "Show the repository asset navigator", Category: "Workspace", Aliases: []string{"library", "asset shelf"}, Context: "Workspace"},
		{ID: "toggle-assets", Label: "Open Assets", Description: "Open the Assets navigator", Category: "Workspace", Aliases: []string{"assets drawer"}, Shortcut: "Mod+B", Context: "Workspace", Customizable: true},
		{ID: "close-assets", Label: "Close Assets", Description: "Close the Assets navigator", Category: "Workspace", Aliases: []string{"hide assets"}, Context: "Workspace"},
		{ID: "toggle-focus-canvas", Label: "Toggle Focus Canvas", Description: "Hide or restore Canvas controls and drawers", Category: "Workspace", Aliases: []string{"zen", "focus mode"}, Shortcut: "Mod+\\", Context: "Workspace", Customizable: true},
		{ID: "show-shortcuts", Label: "Show keyboard shortcuts", Description: "Browse available keyboard shortcuts", Category: "Workspace", Aliases: []string{"help", "shortcut reference"}, Shortcut: "?", Context: "Workspace", Customizable: true},
		{ID: "open-settings", Label: "Open Settings", Description: "Open device preferences", Category: "Workspace", Aliases: []string{"preferences", "settings"}, Shortcut: "Mod+,", Context: "Workspace", Customizable: true},
		{ID: "open-appearance-settings", Label: "Appearance settings", Description: "Open appearance preferences", Category: "Workspace", Aliases: []string{"theme", "density"}, Context: "Workspace"},
		{ID: "rescan-repository", Label: "Rescan repository", Description: "Refresh the repository asset catalog", Category: "Workspace", Aliases: []string{"reload", "refresh"}, Context: "Workspace"},
		{ID: "switch-repository", Label: "Switch repository", Description: "Choose another repository window", Category: "Workspace", Aliases: []string{"open repository", "project picker"}, Context: "Workspace"},
		{ID: "import-media", Label: "Import media", Description: "Choose images or videos to add to this repository", Category: "Workspace", Aliases: []string{"add files", "upload"}, Context: "Workspace"},
		{ID: "show-all-assets", Label: "Show All Assets", Description: "Open the semantic repository catalog", Category: "Assets navigation", Aliases: []string{"catalog"}, Context: "Assets"},
		{ID: "assets-gallery-view", Label: "Show Assets gallery", Description: "Switch Assets to a thumbnail gallery", Category: "Assets navigation", Aliases: []string{"gallery view", "asset grid"}, Shortcut: "Mod+Shift+1", Context: "Assets", Customizable: true},
		{ID: "assets-list-view", Label: "Show Assets list", Description: "Switch Assets to the compact list", Category: "Assets navigation", Aliases: []string{"list view", "asset list"}, Shortcut: "Mod+Shift+2", Context: "Assets", Customizable: true},
		{ID: "assets-gallery-smaller", Label: "Smaller gallery cards", Description: "Reduce the thumbnail gallery card size", Category: "Assets navigation", Aliases: []string{"decrease gallery density", "smaller thumbnails"}, Shortcut: "Mod+Alt+ArrowDown", Context: "Assets"},
		{ID: "assets-gallery-larger", Label: "Larger gallery cards", Description: "Increase the thumbnail gallery card size", Category: "Assets navigation", Aliases: []string{"increase gallery density", "larger thumbnails"}, Shortcut: "Mod+Alt+ArrowUp", Context: "Assets"},
		{ID: "focus-asset-search", Label: "Focus asset search", Description: "Open Assets and focus its search field", Category: "Assets navigation", Aliases: []string{"find asset", "search files"}, Context: "Assets"},
	}
}
