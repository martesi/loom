package nativeui

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

type paletteActionCatalog func() []CommandAction

func nativePaletteCatalog(d *Desktop, c *ui.Context) []CommandAction {
	catalog := paletteCatalogSpecs()
	state := d.paletteEligibilityOnUI(c)
	for index := range catalog {
		action := &catalog[index]
		if override := d.shortcutState().overrides[action.ID]; override != "" {
			if _, rebindable := customizableShortcuts[action.ID]; rebindable {
				action.Shortcut = override
				action.Shortcuts = nil
			}
		}
		action.Enabled, action.DisabledReason = d.paletteActionEligibility(c, action.ID, state)
		if action.Enabled && !paletteActionAllowedInMode(action.ID, d.currentCanvasMode()) {
			action.Enabled = false
			action.DisabledReason = paletteModeDisabledReason(action.ID)
		}
		if action.ID == "rescan-repository" && d.paletteRescanError != "" {
			action.Description += " Last attempt failed: " + d.paletteRescanError
		}
	}
	return catalog
}

func paletteCatalogSpecs() []CommandAction {
	catalog := make([]CommandAction, 0, 72)
	for _, part := range []paletteActionCatalog{
		workspacePaletteCatalog,
		viewPaletteCatalog,
		selectionPaletteCatalog,
		assetPaletteCatalog,
	} {
		catalog = append(catalog, part()...)
	}
	catalog = append(catalog,
		CommandAction{ID: "open-canvas", Label: "Open Canvas", Description: "Show placed assets", Category: "Workspace", Aliases: []string{"canvas"}, Context: "Workspace"},
		CommandAction{ID: "recent-repositories", Label: "Recent repositories", Description: "Return to recent repositories", Category: "Workspace", Aliases: []string{"projects", "repository picker"}, Context: "Workspace"},
	)
	return catalog
}

func eligibleRecentPaletteIDs(actions []CommandAction, recent []string) []string {
	if len(recent) > 6 {
		recent = recent[:6]
	}
	available := make(map[string]bool, len(actions))
	for _, action := range actions {
		available[action.ID] = action.Enabled
	}
	result := make([]string, 0, len(recent))
	seen := make(map[string]struct{}, len(recent))
	for _, id := range recent {
		if !available[id] {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func (d *Desktop) recordPaletteRecentOnUI(id string) {
	if id == "" || id == "show-commands" || id == "search-assets" || id == "show-shortcuts" {
		return
	}
	filtered := make([]string, 0, 6)
	filtered = append(filtered, id)
	for _, prior := range d.paletteRecentIDs {
		if prior != id {
			filtered = append(filtered, prior)
		}
		if len(filtered) == 6 {
			break
		}
	}
	d.paletteRecentIDs = filtered
}

func clonePaletteActions(actions []CommandAction) []CommandAction {
	copyActions := slices.Clone(actions)
	for index := range copyActions {
		copyActions[index].Aliases = slices.Clone(copyActions[index].Aliases)
		copyActions[index].Shortcuts = slices.Clone(copyActions[index].Shortcuts)
	}
	return copyActions
}
