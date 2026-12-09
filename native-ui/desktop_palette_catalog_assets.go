package nativeui

func assetPaletteCatalog() []CommandAction {
	return []CommandAction{
		{ID: "find-in-assets", Label: "Find in Assets", Description: "Select and reveal the active asset in Assets", Category: "Assets navigation", Aliases: []string{"locate file"}, Context: "Canvas selection"},
		{ID: "show-in-folders", Label: "Show in Folders", Description: "Reveal the selected Asset in its physical directory", Category: "Asset metadata and file", Aliases: []string{"show file location", "browse path"}, Context: "Asset selection"},
		{ID: "show-in-file-manager", Label: "Show in File Manager", Description: "Show the selected file or its folder in the system file manager", Category: "Asset metadata and file", Aliases: []string{"reveal in explorer", "reveal in finder"}, Context: "Asset selection"},
		{ID: "move-rename-file", Label: "Rename file", Description: "Rename the selected file in its current folder", Category: "Asset metadata and file", Aliases: []string{"rename asset"}, Context: "Single Asset"},
		{ID: "move-file", Label: "Move file", Description: "Move the selected file to an existing folder in this repository", Category: "Asset metadata and file", Context: "Single Asset"},
		{ID: "add-tag", Label: "Add tag", Description: "Focus the Inspector tag field for the active selection", Category: "Asset metadata and file", Aliases: []string{"tag assets", "metadata"}, Context: "Asset selection"},
		{ID: "save-prompt", Label: "Save prompt", Description: "Save the current prompt from the Inspector", Category: "Asset metadata and file", Aliases: []string{"edit prompt", "prompt text"}, Context: "Asset selection"},
		{ID: "restore-from-trash", Label: "Restore from trash", Description: "Return selected trashed assets to the repository", Category: "Asset metadata and file", Aliases: []string{"restore assets"}, Context: "Asset selection"},
		{ID: "compress-selection", Label: "Compress selected asset", Description: "Open Inspector compression for the selected file", Category: "Asset metadata and file", Aliases: []string{"compress", "optimize media"}, Context: "Asset selection"},
		{ID: "go-to-source", Label: "Go to source", Description: "Navigate to the unambiguous source asset", Category: "Relationships", Aliases: []string{"source image"}, Context: "Canvas selection"},
		{ID: "go-to-derived", Label: "Go to derived", Description: "Navigate to the unambiguous derived asset", Category: "Relationships", Aliases: []string{"derived image"}, Context: "Canvas selection"},
		{ID: "remove-selected-relationships", Label: "Remove selected relationships", Description: "Unlink the selected Canvas relationships", Category: "Relationships", Aliases: []string{"unlink"}, Shortcut: "Delete", Shortcuts: []string{"Delete", "Backspace"}, Context: "Canvas relationships"},
		{ID: "reverse-relationship", Label: "Reverse relationship", Description: "Reverse the selected relationship", Category: "Relationships", Aliases: []string{"reverse edge"}, Context: "One Canvas relationship"},
		{ID: "remove-relationship", Label: "Remove relationship", Description: "Unlink the selected relationship", Category: "Relationships", Aliases: []string{"unlink"}, Context: "One relationship"},
		{ID: "purge-selection", Label: "Permanently purge selected assets", Description: "Permanently remove selected files and metadata", Category: "Clipboard and lifecycle", Aliases: []string{"permanent delete"}, Shortcut: "Shift+Delete", Shortcuts: []string{"Shift+Delete", "Shift+Backspace"}, Context: "Active selection"},
		{ID: "copy-original", Label: "Copy original media", Description: "Copy original files for the active selection", Category: "Clipboard and lifecycle", Aliases: []string{"copy assets"}, Shortcut: "Mod+C", Context: "Active selection"},
		{ID: "copy-converted", Label: "Copy converted media", Description: "Copy converted output when a converter is available", Category: "Clipboard and lifecycle", Aliases: []string{"convert and copy"}, Shortcut: "Mod+Shift+C", Context: "Active selection"},
		{ID: "paste-media", Label: "Paste media", Description: "Import copied or native clipboard media", Category: "Clipboard and lifecycle", Aliases: []string{"paste files"}, Shortcut: "Mod+V", Context: "Active surface"},
		{ID: "undo", Label: "Undo", Description: "Undo the last repository operation", Category: "Clipboard and lifecycle", Aliases: []string{"revert"}, Shortcut: "Mod+Z", Context: "Workspace"},
		{ID: "redo", Label: "Redo", Description: "Redo the last undone repository operation", Category: "Clipboard and lifecycle", Aliases: []string{"reapply"}, Shortcut: "Mod+Shift+Z", Shortcuts: []string{"Mod+Shift+Z", "Ctrl+Y"}, Context: "Workspace"},
	}
}
