package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) installAssetLayoutShortcuts(c *ui.Context) {
	d.installSelectAllShortcut(c)
	run := func(id string) {
		d.runOnUI(func() {
			if !d.competingTrashModalOnUI() && d.trashConfirmation == nil {
				d.runPaletteActionOnUI(id, c)
			}
		})
	}
	for _, id := range [...]string{"assets-gallery-view", "assets-list-view"} {
		d.onCustomizableShortcut(c, id, func() { run(id) })
	}
	for _, shortcut := range [...]struct {
		mods ui.Modifiers
		key  ui.Key
		id   string
	}{
		{ui.Cmd | ui.Alt, ui.KeyDown, "assets-gallery-smaller"},
		{ui.Cmd | ui.Alt, ui.KeyUp, "assets-gallery-larger"},
	} {
		c.OnWindowShortcut(shortcut.mods, shortcut.key, func() { run(shortcut.id) })
	}
}

func (d *Desktop) runAssetNavigatorCommandOnUI(c *ui.Context, id string) {
	if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return
	}
	drawer := d.canvasDrawersAvailableOnUI()
	if drawer {
		if !d.setCanvasDrawerOpenOnUI(c, false, true) {
			return
		}
	} else {
		d.changePageOnUI(assetsPage)
	}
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
	case "assets-gallery-smaller", "assets-gallery-larger":
		d.showAllAssetsOnUI()
		delta := 1
		if id == "assets-gallery-smaller" {
			delta = -1
		}
		d.changeGallerySizeOnUI(delta)
	case "focus-asset-search":
		d.showAllAssetsOnUI()
		d.focusAssetSearch = true
	}
	if !d.focusAssetSearch {
		if drawer {
			d.canvasDrawers.focus = assetsDrawerFocus
		} else {
			d.pageFocus.Focus(c)
		}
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
	if d.drawerAssetsVisibleOnUI() {
		d.canvasDrawers.assetsActive = true
	}
	d.bumpPaletteContextOnUI()
	d.pruneAssetListSelectionOnUI()
	if d.page == canvasPage {
		d.pruneDrawerAssetSelectionOnUI()
		return
	}
	if d.selectedID > 0 && !d.selectedAssetMatchesFilters() {
		d.selectAssetOnUI(0)
	}
}

func renderAssetSearch(c *ui.Context, actions workspaceActions) ui.Element {
	query := actions.AssetSearch
	input := ui.TextInput(c, &query).Grow(1).MinWidth(0).Label("Search Assets").Placeholder("Search Assets")
	if actions.AssetSearchFocus != nil {
		input.Bind(actions.AssetSearchFocus)
	}
	if input.Changed() {
		actions.SetAssetSearch(query)
	}
	return input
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
