package nativeui

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

type inspectorScope struct {
	path       string
	generation uint64
	page       workspacePage
	drawer     bool
	folder     *assetFolderView
	ids        []int64
}

type inspectorRecord struct {
	image        service.ImageInfo
	tags         []service.TagInfo
	moveIdentity string
}

type inspectorState struct {
	docked                           bool
	scope                            inspectorScope
	records                          []inspectorRecord
	busy, dirty, mixed, confirm      bool
	message, draftTag, draftPrompt   string
	focusTarget, draftName           string
	tagField, promptField, nameField ui.Element
	draftMove                        string
	moveField                        ui.Element
	move                             *inspectorMoveRequest
}

type inspectorEdit struct {
	addTag     string
	removeTag  int64
	savePrompt bool
	prompt     string
}

func (d *Desktop) inspectorFileSelectionReadyOnUI() bool {
	if !d.assetLifecycleReadyOnUI() || d.paletteRescanPending || d.trashConfirmation != nil {
		return false
	}
	switch d.page {
	case assetsPage:
		return !d.trashViewOnUI() && !d.hasMultipleAssetListRowsOnUI() && d.selectedAssetMatchesFilters()
	case canvasPage:
		if d.inspectorUsesAssetsSelectionOnUI() {
			return len(d.inspectorScopeOnUI().ids) == 1
		}
		return modeCanvasContains(d.workspace.Canvas, d.workspace.Mode, d.selectedID)
	default:
		return false
	}
}

func (d *Desktop) inspectorScopeOnUI() inspectorScope {
	return d.inspectorScopeForLifecycleOnUI(nil)
}

func (d *Desktop) inspectorScopeForLifecycleOnUI(confirm *assetTrashConfirmation) inspectorScope {
	if d.closed || d.loading || d.workspace == nil || d.dispatcher == nil ||
		d.lightbox != nil || d.trashConfirmation != confirm || d.assetLifecycleCommandID != 0 || d.modeReconciliationRequired {
		return inspectorScope{}
	}
	scope := inspectorScope{path: d.workspace.Repository.Path, generation: d.generation, page: d.page}
	if d.inspectorUsesAssetsSelectionOnUI() {
		scope.page, scope.drawer = assetsPage, true
		scope.ids = slices.Clone(d.canvasDrawers.assetsSelection)
	} else if d.selectedID > 0 {
		scope.ids = []int64{d.selectedID}
	}
	if len(scope.ids) == 0 {
		return inspectorScope{}
	}
	switch scope.page {
	case assetsPage:
		scope.folder = d.assetFolder
		if d.trashViewOnUI() || scope.folder != nil && (scope.folder.pending || scope.folder.failed) {
			return inspectorScope{}
		}
		if !scope.drawer {
			scope.ids = append(scope.ids, d.selectedAssetIDs...)
		}
	case canvasPage:
		scope.ids = append(scope.ids, d.selectedCanvasIDs...)
	default:
		return inspectorScope{}
	}
	slices.Sort(scope.ids)
	scope.ids = slices.Compact(scope.ids)
	if scope.page == assetsPage {
		// Do not silently edit just the primary row or a subset after the
		// Assets filter, status or folder changes.
		rows, indices := d.currentVisibleAssetRowsOnUI()
		if scope.drawer && scope.folder != nil && !d.drawerAssetsVisibleOnUI() {
			rows = scope.folder.rows
			indices = visibleAssetIndices(rows, nil, func(service.LibraryRow) bool { return true })
		}
		remaining := len(scope.ids)
		for i := range indices {
			row := rows[i]
			if _, selected := slices.BinarySearch(scope.ids, row.ID); selected {
				if row.Trashed {
					return inspectorScope{}
				}
				remaining--
				if remaining == 0 {
					return scope
				}
			}
		}
		return inspectorScope{}
	}
	for _, id := range scope.ids {
		if _, found := lightboxAsset(d.workspace, id); !found {
			return inspectorScope{}
		}
	}
	return scope
}

func (d *Desktop) inspectorScopeCurrentOnUI(want inspectorScope) bool {
	return want.matches(d.inspectorScopeOnUI())
}

func (want inspectorScope) matches(current inspectorScope) bool {
	return want.path != "" && want.path == current.path && want.generation == current.generation &&
		want.page == current.page && want.drawer == current.drawer && want.folder == current.folder && slices.Equal(want.ids, current.ids)
}

func (d *Desktop) inspectorActionOnUI() func() {
	scope := d.inspectorScopeOnUI()
	if scope.path == "" {
		return nil
	}
	return func() {
		if d.inspectorScopeCurrentOnUI(scope) {
			d.openInspectorOnUI(scope, "")
		}
	}
}

func (d *Desktop) inspectorUsesAssetsSelectionOnUI() bool {
	drawers := &d.canvasDrawers
	return d.drawerOwnsAssetSelectionOnUI() || d.retainedAssetsUseCatalogOnUI() ||
		d.page == canvasPage && drawers.inspectorOpen && !drawers.assetsOpen && drawers.assetsActive
}

func (d *Desktop) requestPaletteInspectorOnUI(target string) bool {
	scope := d.inspectorScopeOnUI()
	if scope.path == "" {
		return false
	}
	docked := d.canvasDrawersAvailableOnUI()
	if docked && (!d.canvasDrawers.inspectorOpen || d.focusCanvas) {
		if !d.setCanvasDrawerOpenOnUI(true, true) {
			return false
		}
		// At narrow widths the opposite drawer closes, but an Inspector
		// command must keep the asset selection that launched it.
		if scope.drawer {
			d.canvasDrawers.assetsActive = true
		}
	}
	d.openInspectorOnUI(scope, target)
	if d.inspector == nil || !d.inspector.scope.matches(scope) {
		return false
	}
	if docked {
		d.inspector.docked = true
	}
	return true
}

func (d *Desktop) openInspectorOnUI(scope inspectorScope, focus string) {
	if !extendedWorkspace {
		return
	}
	if !d.inspectorScopeCurrentOnUI(scope) {
		return
	}
	if d.inspector != nil && d.inspectorScopeCurrentOnUI(d.inspector.scope) {
		d.inspector.focusTarget = focus
		return
	}
	d.closeInspectorOnUI()
	s := &inspectorState{scope: scope, docked: d.canvasDrawers.inspectorVisible, focusTarget: focus}
	d.inspector = s
	d.runInspectorWorkOnUI(s, inspectorEdit{})
}

func (d *Desktop) runInspectorWorkOnUI(s *inspectorState, edit inspectorEdit) {
	if d.inspector != s || s.busy || !d.inspectorScopeCurrentOnUI(s.scope) ||
		edit != (inspectorEdit{}) && d.arrangeCommandID != 0 {
		return
	}
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	s.busy, s.message = true, ""
	scope := s.scope
	go func() {
		defer done()
		records, err := readInspectorRecords(scope)
		d.dispatch(scope.generation, func() {
			if d.inspector != s || !d.inspectorScopeCurrentOnUI(scope) {
				return
			}
			if edit == (inspectorEdit{}) || err != nil {
				d.finishInspectorWorkOnUI(s, inspectorEdit{}, records, nil, err)
				return
			}
			// A repository or selection can change during the read. Only the
			// UI owner can admit a write against this exact Inspector session.
			d.writeInspectorEditOnUI(s, records, edit)
		})
	}()
}

func (d *Desktop) writeInspectorEditOnUI(s *inspectorState, before []inspectorRecord, edit inspectorEdit) {
	done := d.trackNoOwnerWork()
	if done == nil {
		return
	}
	scope := s.scope
	go func() {
		defer done()
		writeErr := writeInspectorEdit(scope, before, edit)
		records, readErr := readInspectorRecords(scope)
		d.dispatch(scope.generation, func() {
			d.finishInspectorWorkOnUI(s, edit, records, writeErr, readErr)
		})
	}()
}

func (d *Desktop) finishInspectorWorkOnUI(s *inspectorState, edit inspectorEdit, records []inspectorRecord, writeErr, readErr error) {
	if err := errors.Join(writeErr, readErr); err != nil {
		log.Printf("native inspector operation=metadata cause_type=%T: %v", err, err)
	}
	if d.workspace == nil || d.workspace.Repository.Path != s.scope.path {
		return
	}
	if edit != (inspectorEdit{}) && len(records) > 0 {
		d.refreshInspectorMetadataOnUI(records)
	}
	if d.inspector != s || !d.inspectorScopeCurrentOnUI(s.scope) {
		return
	}
	s.busy = false
	switch {
	case readErr != nil:
		s.message = "Selected metadata could not be read. Close and try again."
	case writeErr != nil:
		s.message = "Some edits failed. Review the current metadata before retrying."
	case edit != (inspectorEdit{}):
		s.message = "Metadata saved."
	}
	if len(records) == 1 && (len(s.records) != 1 || s.draftName == s.records[0].image.FileName) {
		s.draftName = records[0].image.FileName
	}
	if len(records) == 1 && len(s.records) == 1 && records[0].image.FilePath == s.records[0].image.FilePath {
		// A metadata refresh does not authorize a replacement at the same path.
		records[0].moveIdentity = s.records[0].moveIdentity
	}
	s.records = records
	if !s.dirty || edit.savePrompt && writeErr == nil && readErr == nil {
		s.resetPrompt()
	}
	if edit.addTag != "" && writeErr == nil && readErr == nil {
		s.draftTag = ""
	}
}

func writeInspectorEdit(scope inspectorScope, before []inspectorRecord, edit inspectorEdit) (writeErr error) {
	tags, prompts := &service.TagService{}, &service.PromptService{}
	for _, record := range before {
		id := record.image.ID
		var err error
		switch {
		case edit.addTag != "":
			_, err = tags.AddTag(scope.path, id, edit.addTag)
		case edit.removeTag > 0:
			err = tags.RemoveTag(scope.path, id, edit.removeTag)
		case edit.savePrompt && edit.prompt == "":
			err = prompts.DetachPrompt(scope.path, id)
		case edit.savePrompt && record.image.PromptText == edit.prompt:
			// Keep the name and negative text for an unchanged prompt.
		case edit.savePrompt:
			_, err = prompts.CreateAndAttachPrompt(scope.path, id, "", edit.prompt, record.image.PromptNegative)
		}
		if err != nil {
			writeErr = errors.Join(writeErr, fmt.Errorf("update selected asset %d: %w", id, err))
		}
	}
	return writeErr
}

func readInspectorRecords(scope inspectorScope) ([]inspectorRecord, error) {
	records := make([]inspectorRecord, 0, len(scope.ids))
	images, tags := &service.ImageService{}, &service.TagService{}
	for _, id := range scope.ids {
		image, err := images.GetImage(scope.path, id)
		if err != nil {
			return nil, err
		}
		if image == nil || image.Trashed {
			return nil, fmt.Errorf("selected asset %d is unavailable", id)
		}
		assetTags, err := tags.TagsForImage(scope.path, id)
		if err != nil {
			return nil, err
		}
		record := inspectorRecord{image: *image, tags: assetTags}
		if service.InspectorMoveSupported() && len(scope.ids) == 1 && !image.Missing {
			record.moveIdentity = store.MoveFileIdentity(scope.path, image.FilePath)
		}
		records = append(records, record)
	}
	return records, nil
}

func (s *inspectorState) resetPrompt() {
	s.dirty, s.mixed, s.confirm = false, false, false
	s.draftPrompt = ""
	if len(s.records) == 0 {
		return
	}
	value := s.records[0].image.PromptText
	for _, record := range s.records[1:] {
		if record.image.PromptText != value {
			s.mixed = true
			return
		}
	}
	s.draftPrompt = value
}

func (s *inspectorState) promptChanged() bool {
	for _, record := range s.records {
		if record.image.PromptText != s.draftPrompt {
			return true
		}
	}
	return false
}

func (d *Desktop) refreshInspectorMetadataOnUI(records []inspectorRecord) {
	byID := make(map[int64]inspectorRecord, len(records))
	for _, record := range records {
		byID[record.image.ID] = record
	}
	filterName := func(catalog assetTagFilterCatalog, key int) string {
		if key > 0 && key <= len(catalog.options) {
			return catalog.options[key-1].name
		}
		return ""
	}
	findFilter := func(catalog assetTagFilterCatalog, name string) int {
		for i, option := range catalog.options {
			if option.name == name {
				return i + 1
			}
		}
		return 0
	}
	activeFilter := filterName(d.tagFilterCatalog, d.tagFilterKey)
	assetFilter := filterName(d.currentAssetTagCatalog(), d.currentAssetTagKey())
	updateInspectorRows(d.workspace.Assets, byID)
	updateInspectorRows(d.workspace.ArchivedAssets, byID)
	updateInspectorRows(d.workspace.allAssets, byID)
	for _, row := range d.workspace.Assets {
		if _, edited := byID[row.ID]; edited {
			if _, active := d.workspace.relations.active[row.ID]; active {
				d.workspace.relations.active[row.ID] = row
			}
		}
	}
	if folder := d.assetFolder; folder != nil {
		updateInspectorRows(folder.rows, byID)
		if folder.pending {
			// The folder query can have read an older catalog before this
			// edit was confirmed. Keep the change with that request only.
			if folder.pendingMetadata == nil {
				folder.pendingMetadata = make(map[int64]inspectorRecord)
			}
			maps.Copy(folder.pendingMetadata, byID)
		}
	}
	d.tagFilterCatalog = buildAssetTagFilterCatalog(d.workspace.Assets)
	d.assetTagFilterCatalog = d.tagFilterCatalog
	if d.assetStatus != assetStatusActive {
		d.assetTagFilterCatalog = buildAssetTagFilterCatalog(d.workspace.assetSnapshot(d.assetStatus))
	}
	d.tagFilterKey = findFilter(d.tagFilterCatalog, activeFilter)
	d.assetTagFilterKey = findFilter(d.assetTagFilterCatalog, assetFilter)
	d.cancelPaletteAssetSearchOnUI(true)
	d.bumpPaletteContextOnUI()
}

func updateInspectorRows(rows []service.LibraryRow, updates map[int64]inspectorRecord) {
	for i := range rows {
		record, found := updates[rows[i].ID]
		if !found {
			continue
		}
		rows[i].Tags = make([]string, len(record.tags))
		for j, tag := range record.tags {
			rows[i].Tags[j] = tag.Name
		}
		rows[i].PromptText = record.image.PromptText
	}
}

func (d *Desktop) confirmInspectorPromptOnUI(s *inspectorState) {
	s.confirm = false
	d.runInspectorWorkOnUI(s, inspectorEdit{savePrompt: true, prompt: s.draftPrompt})
}

func (d *Desktop) submitInspectorTagOnUI(s *inspectorState) {
	tag := strings.TrimSpace(s.draftTag)
	if tag == "" {
		s.message = "Enter a tag name."
		return
	}
	d.runInspectorWorkOnUI(s, inspectorEdit{addTag: tag})
}
