package nativeui

import (
	"strings"
	"unicode"
	"unicode/utf8"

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
	if d.assetGallery != gallery {
		d.assetGallery = gallery
		d.clearAssetsPostersOnUI()
		d.clearDrawerPostersOnUI()
	}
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

type assetSearchResults struct {
	workspace     *WorkspaceData
	revision      uint64
	statusVersion uint64
	status        assetStatusMode
	query         string
	filter        assetSearchFilter
	rows          map[int64]bool
}

func (d *Desktop) assetSearchMatcherOnUI() func(service.LibraryRow) bool {
	if d.assetSearch == "" || d.workspace == nil {
		d.assetSearchResults = nil
		return func(service.LibraryRow) bool { return true }
	}
	cached := d.assetSearchResults
	// Catalog refresh can advance the status version before the palette revision.
	if cached == nil || cached.workspace != d.workspace || cached.revision != d.paletteContextRevision ||
		cached.status != d.assetStatus || cached.statusVersion != d.assetStatusVersion || cached.query != d.assetSearch {
		cached = &assetSearchResults{
			workspace: d.workspace, revision: d.paletteContextRevision, statusVersion: d.assetStatusVersion,
			status: d.assetStatus, query: d.assetSearch,
			filter: newAssetSearchFilter(d.assetSearch, d.workspace.Repository.Path), rows: make(map[int64]bool),
		}
		d.assetSearchResults = cached
	}
	return cached.matches
}

func (cached *assetSearchResults) matches(row service.LibraryRow) bool {
	if match, found := cached.rows[row.ID]; found {
		return match
	}
	match := cached.filter.matches(row)
	cached.rows[row.ID] = match
	return match
}

type assetSearchFilter struct {
	terms      []string
	repository string
	fuzzy      map[[2]string]bool
}

func newAssetSearchFilter(query, repository string) assetSearchFilter {
	return assetSearchFilter{
		terms: nativeAssetSearchTokens(query), repository: repository,
		fuzzy: make(map[[2]string]bool),
	}
}

func (filter assetSearchFilter) matches(row service.LibraryRow) bool {
	if len(filter.terms) == 0 {
		return true
	}
	// Use the same metadata as @ search without ranking visible Assets.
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
		if !matched && !containsASCIIDigit(term) && utf8.RuneCountInString(term) >= 5 {
			for _, field := range fields {
				for token := range strings.FieldsFuncSeq(field, func(r rune) bool {
					return !unicode.IsLetter(r) && !unicode.IsNumber(r)
				}) {
					if filter.fuzzyMatch(term, token) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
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

// Reuse results for recurring filename, path, tag and prompt words during a
// filter pass without retaining the entire library's vocabulary.
func (filter assetSearchFilter) fuzzyMatch(term, token string) bool {
	key := [2]string{term, token}
	if matched, ok := filter.fuzzy[key]; ok {
		return matched
	}
	matched := fuzzyAssetTokenMatch(term, token)
	if len(filter.fuzzy) < 256 {
		filter.fuzzy[key] = matched
	}
	return matched
}
