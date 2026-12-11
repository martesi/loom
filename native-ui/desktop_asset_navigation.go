package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) installAssetLayoutShortcuts(c *ui.Context) {
	for _, shortcut := range [...]struct {
		key ui.Key
		id  string
	}{{ui.Key1, "assets-gallery-view"}, {ui.Key2, "assets-list-view"}} {
		c.OnWindowShortcut(ui.Cmd|ui.Shift, shortcut.key, func() {
			d.runOnUI(func() {
				if !d.competingTrashModalOnUI() && d.trashConfirmation == nil {
					d.runPaletteActionOnUI(shortcut.id, c)
				}
			})
		})
	}
}

func (d *Desktop) runAssetNavigatorCommandOnUI(c *ui.Context, id string) {
	if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return
	}
	d.changePageOnUI(assetsPage)
	switch id {
	case "show-folders":
		if d.assetFolder == nil {
			d.changeAssetFolderOnUI("")
		}
	case "show-all-assets":
		d.showAllAssetsOnUI()
	case "assets-gallery-view", "assets-list-view":
		d.showAllAssetsOnUI()
		d.setAssetGalleryOnUI(id == "assets-gallery-view")
	case "focus-asset-search":
		d.showAllAssetsOnUI()
		d.focusAssetSearch = true
	}
	if !d.focusAssetSearch {
		d.pageFocus.Focus(c)
	}
	d.recordPaletteRecentOnUI(id)
}

func (d *Desktop) setAssetGalleryOnUI(gallery bool) {
	d.assetGallery = gallery
}

func (d *Desktop) setAssetSearchOnUI(query string) {
	if d.assetSearch == query || d.workspace == nil {
		return
	}
	d.assetSearch = query
	d.bumpPaletteContextOnUI()
	d.pruneAssetListSelectionOnUI()
	if d.selectedID > 0 && !d.selectedAssetMatchesFilters() {
		d.selectAssetOnUI(0)
	}
}

func renderAssetSearch(c *ui.Context, actions workspaceActions) {
	ui.Row(c).FillWidth().Padding(4, 16).Children(func() {
		query := actions.AssetSearch
		input := ui.TextInput(c, &query).FillWidth().Label("Search Assets").Placeholder("Search names, tags, paths, or prompts")
		if actions.AssetSearchFocus != nil {
			input.Bind(actions.AssetSearchFocus)
		}
		if input.Changed() {
			actions.SetAssetSearch(query)
		}
	})
}

type assetSearchFilter struct {
	terms      []string
	repository string
}

func newAssetSearchFilter(query, repository string) assetSearchFilter {
	return assetSearchFilter{terms: nativeAssetSearchTokens(query), repository: repository}
}

func (filter assetSearchFilter) matches(row service.LibraryRow) bool {
	if len(filter.terms) == 0 {
		return true
	}
	// Match the same fields as @ search without ranking visible Assets or
	// running edit-distance calculations as the list renders.
	fields := [...]string{
		normalizePaletteSearchText(row.FileName),
		normalizePaletteSearchText(repositoryRelativeAssetPath(filter.repository, row.FilePath)),
		normalizePaletteSearchText(row.PromptText),
		normalizePaletteSearchText(strings.Join(row.Tags, " ")),
	}
	for _, term := range filter.terms {
		matched := false
		for _, field := range fields {
			if pathFragmentMatch(field, term) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}
