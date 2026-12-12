package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
)

func (d *Desktop) installAssetLayoutShortcuts() {
	d.installSelectAllShortcut()
	run := func(id string) {
		d.runOnUI(func() {
			if !d.competingTrashModalOnUI() && d.trashConfirmation == nil {
				d.runPaletteActionOnUI(id)
			}
		})
	}
	for _, id := range [...]string{"assets-gallery-view", "assets-list-view"} {
		d.onCustomizableShortcut(id, func() { run(id) })
	}
	for _, shortcut := range [...]struct {
		mods ui.Modifiers
		key  ui.Key
		id   string
	}{
		{ui.Cmd | ui.Alt, ui.KeyDown, "assets-gallery-smaller"},
		{ui.Cmd | ui.Alt, ui.KeyUp, "assets-gallery-larger"},
	} {
		// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
		ui.Shortcut(shortcut.mods, shortcut.key, func() { run(shortcut.id) })
	}
}

func (d *Desktop) runAssetNavigatorCommandOnUI(id string) {
	if d.competingTrashModalOnUI() || d.trashConfirmation != nil {
		return
	}
	drawer := d.canvasDrawersAvailableOnUI()
	if drawer {
		if !d.setCanvasDrawerOpenOnUI(false, true) {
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
		d.canvasDrawers.focus = noCanvasDrawerFocus
		for presentation := range d.presentations {
			context := presentation.context
			d.deferUIEffect(func() {
				context.Post(func() {
					// Let the old palette close and the drawer mount first.
					context.Post(func() { d.runOnUI(d.restoreAssetSearchFocusOnUI) })
				})
			})
		}
	}
	if !d.focusAssetSearch {
		if drawer {
			d.canvasDrawers.focus = assetsDrawerFocus
		} else {
			d.pageFocus.Focus()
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

func renderAssetSearch(actions workspaceActions) *ui.TextInputElement {
	query := ui.NewSignal(actions.AssetSearch)
	if actions.ReadAssetBrowse != nil {
		ui.Watch(func() string { return actions.ReadAssetBrowse().search }, func(next, _ string) {
			query.Set(next)
		})
	}
	input := ui.TextInput(query).Placeholder("Search Assets")
	input.Style(s.Grow(1), s.MinWidth(0)).Label("Search Assets")
	if actions.AssetSearchFocus != nil {
		input.Ref(actions.AssetSearchFocus)
	}
	if actions.TakeAssetSearchFocus != nil && actions.TakeAssetSearchFocus() {
		input.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}
	if actions.SetAssetSearch != nil {
		input.OnChange(func() { actions.SetAssetSearch(query.Get()) })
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

func (d *Desktop) restoreAssetSearchFocusOnUI() {
	if d.focusAssetSearch && (d.page == assetsPage || d.drawerAssetsVisibleOnUI()) &&
		d.assetFolder == nil && d.assetSearchFocus.Valid() {
		d.focusAssetSearch = false
		d.assetSearchFocus.Focus()
	}
}
