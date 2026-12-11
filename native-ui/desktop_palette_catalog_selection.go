package nativeui

func selectionPaletteCatalog() []CommandAction {
	return []CommandAction{
		{ID: "select-all", Label: "Select all in active surface", Description: "Select all visible Assets or placed Canvas items", Category: "Selection", Aliases: []string{"select everything"}, Shortcut: "Mod+A", Context: "Active surface"},
		{ID: "select-all-canvas", Label: "Select all", Description: "Select every placed Canvas item", Category: "Selection", Aliases: []string{"select all canvas items"}, Context: "Canvas"},
		{ID: "clear-selection", Label: "Clear selection", Description: "Clear the active Canvas selection", Category: "Selection", Aliases: []string{"deselect"}, Shortcut: "Escape", Context: "Canvas selection"},
		{ID: "preview-selection", Label: "Preview", Description: "Open the selected Canvas image in the preview viewer", Category: "Selection", Aliases: []string{"lightbox", "view image"}, Context: "Canvas selection"},
		{ID: "locate-selection", Label: "Locate in Assets", Description: "Reveal the selected Canvas item in Assets", Category: "Selection", Aliases: []string{"find in assets", "show in library"}, Context: "Canvas selection"},
		{ID: "align-horizontal", Label: "Align horizontally", Description: "Align selected Canvas items along one row", Category: "Selection", Aliases: []string{"align row"}, Context: "Canvas selection"},
		{ID: "align-vertical", Label: "Align vertically", Description: "Align selected Canvas items along one column", Category: "Selection", Aliases: []string{"align column"}, Context: "Canvas selection"},
		{ID: "trash-selection", Label: "Trash selected Assets", Description: "Move selected Assets to the repository trash", Category: "Clipboard and lifecycle", Aliases: []string{"delete assets"}, Shortcut: "Delete", Shortcuts: []string{"Delete", "Backspace"}, Context: "Assets selection"},
		{ID: "archive-selection", Label: "Archive", Description: "Hide selected assets from the active catalog", Category: "Asset metadata and file", Aliases: []string{"hide assets"}, Context: "Assets selection"},
		{ID: "unarchive-selection", Label: "Unarchive", Description: "Return selected assets to the active catalog", Category: "Asset metadata and file", Aliases: []string{"show archived assets"}, Context: "Assets selection"},
	}
}
