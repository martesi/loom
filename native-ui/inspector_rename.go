package nativeui

import (
	"cmp"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"loom/internal/service"
	"loom/internal/store"
)

func (d *Desktop) renderInspectorRename(s *inspectorState) {
	if len(s.records) != 1 || s.records[0].image.Missing {
		return
	}
	image := s.records[0].image
	disabled := s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI()
	ui.Row().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		draft := ui.NewSignal(s.draftName)
		field := ui.TextInput(draft)
		field.OnChange(func() { d.runOnUI(func() { s.draftName = draft.Peek() }) })
		enabled := func() bool {
			value := strings.TrimSpace(draft.Get())
			return !disabled && value != "" && value != image.FileName
		}
		submit := func() {
			d.runOnUI(func() {
				if enabled() {
					d.submitInspectorRenameOnUI(s, image, strings.TrimSpace(draft.Peek()))
				}
			})
		}
		field.OnSubmit(submit).Style(style.Grow(1)).Label("Rename file").Disabled(disabled).Ref(&s.nameField)
		ui.Button("Rename").Disabled(func() bool { return !enabled() }).OnClick(submit)
	})
	if !disabled && s.focusTarget == "rename" {
		s.nameField.Focus()
		s.focusTarget = ""
	}
}

func (d *Desktop) submitInspectorRenameOnUI(s *inspectorState, image service.ImageInfo, name string) {
	if d.inspector != s || s.busy || s.confirm || !d.inspectorFileSelectionReadyOnUI() ||
		!d.inspectorScopeCurrentOnUI(s.scope) || len(s.scope.ids) != 1 || s.scope.ids[0] != image.ID || image.Missing {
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
		updated, err := renameAssetAndReadback(scope.path, image.ID, image.FilePath, name)
		d.dispatch(scope.generation, func() {
			d.finishInspectorRenameOnUI(s, image.FilePath, updated, err)
		})
	}()
}

func renameAssetAndReadback(repo string, id int64, expectedPath, name string) (*service.ImageInfo, error) {
	path, err := service.RenameImageFile(repo, id, expectedPath, name)
	if path == "" {
		return nil, err
	}
	updated, readErr := (&service.ImageService{}).GetImage(repo, id)
	if readErr != nil || updated == nil || updated.FilePath != path || updated.Missing || updated.Trashed {
		return nil, errors.Join(err, service.ErrImageRenameUnconfirmed, readErr)
	}
	return updated, err
}

func renameAssetFeedback(updated *service.ImageInfo, err error) string {
	switch {
	case err == nil && updated != nil:
		return "Renamed to " + updated.FileName + "."
	case errors.Is(err, service.ErrInvalidImageName):
		return "Enter a valid media file name without a folder path."
	case errors.Is(err, service.ErrStaleImagePath):
		return "The selected file changed or is unavailable. Select it again."
	case err == nil:
		return "No change to the file name."
	}
	log.Printf("loom: rename asset cause_type=%T: %v", err, err)
	if errors.Is(err, service.ErrImageRenameUnconfirmed) {
		if updated != nil {
			return "Rename could not be confirmed. The file location was refreshed."
		}
		return "Rename could not be confirmed. Reopen the repository before retrying."
	}
	return "Rename failed. Check the file and try again."
}

func (d *Desktop) finishInspectorRenameOnUI(s *inspectorState, oldPath string, updated *service.ImageInfo, err error) {
	observed := updated != nil && (err == nil || errors.Is(err, service.ErrImageRenameUnconfirmed))
	if observed && d.workspace != nil && d.workspace.Repository.Path == s.scope.path {
		d.updateRenamedAssetOnUI(oldPath, *updated)
	}
	message := renameAssetFeedback(updated, err)
	if d.inspector != s || !d.inspectorScopeCurrentOnUI(s.scope) {
		return
	}
	s.busy, s.message = false, message
	if observed {
		s.records[0].image = *updated
		s.draftName = updated.FileName
	}
}

func (d *Desktop) updateRenamedAssetOnUI(oldPath string, renamed service.ImageInfo) {
	id := renamed.ID
	if oldPath != renamed.FilePath {
		key := canvasPosterKey{id: id, isVideo: store.IsVideoFile(oldPath)}
		if _, visited := d.retainedPosters[key]; visited {
			delete(d.retainedPosters, key)
			d.canvasPosterRevision++
			d.clearPostersOnUI()
		}
	}
	update := func(rows []service.LibraryRow) {
		for i := range rows {
			if rows[i].ID == id && rows[i].FilePath == oldPath {
				rows[i].FileName, rows[i].FilePath, rows[i].ThumbURL = renamed.FileName, renamed.FilePath, renamed.ThumbURL
				break
			}
		}
	}
	update(d.workspace.Assets)
	update(d.workspace.ArchivedAssets)
	update(d.workspace.allAssets)
	// The retained Assets view follows the catalog version, not in-place row edits.
	d.assetStatusVersion++
	if row, ok := d.workspace.relations.active[id]; ok && row.FilePath == oldPath {
		row.FileName, row.FilePath, row.ThumbURL = renamed.FileName, renamed.FilePath, renamed.ThumbURL
		d.workspace.relations.active[id] = row
	}
	if canvas := d.workspace.Canvas; canvas != nil {
		for i := range canvas.Images {
			if canvas.Images[i].ID == id && canvas.Images[i].FilePath == oldPath {
				// Canvas poster demand uses the snapshot pointer to reject old
				// cache requests, including renames with an unchanged media kind.
				next := *canvas
				next.Images = slices.Clone(canvas.Images)
				image := &next.Images[i]
				image.FileName, image.FilePath, image.ThumbURL = renamed.FileName, renamed.FilePath, renamed.ThumbURL
				image.PreviewURL, image.FullURL = renamed.PreviewURL, renamed.FullURL
				d.workspace.Canvas = &next
				break
			}
		}
	}
	if folder := d.assetFolder; folder != nil && slices.Contains(folder.deck, id) {
		relative, err := filepath.Rel(filepath.Join(d.workspace.Repository.Path, folder.path), filepath.Dir(renamed.FilePath))
		if err != nil || relative != "." {
			folder.rows = slices.DeleteFunc(folder.rows, func(row service.LibraryRow) bool { return row.ID == id })
			folder.deck = slices.DeleteFunc(folder.deck, func(member int64) bool { return member == id })
			if d.page == assetsPage && d.selectedID == id {
				d.selectAssetOnUI(0)
			}
			drawers := &d.canvasDrawers
			drawers.assetsSelection = slices.DeleteFunc(drawers.assetsSelection, func(member int64) bool { return member == id })
			if drawers.assetsAnchor == id {
				drawers.assetsAnchor = 0
			}
			if drawers.assetsRevealID == id {
				drawers.assetsRevealID = 0
			}
		} else {
			update(folder.rows)
			paths := make(map[int64]string, len(folder.rows))
			for _, row := range folder.rows {
				paths[row.ID] = row.FilePath
			}
			slices.SortFunc(folder.deck, func(a, b int64) int { return cmp.Compare(paths[a], paths[b]) })
		}
	}
	if d.selectedID == id && d.page == assetsPage && d.preview != nil {
		// The rendition token includes the source path, even at the same tier.
		d.previewStatus = previewViewState{Kind: previewViewLoading}
		d.clearPreviewBitmap()
		d.deferUIEffect(d.preview.cancelSelection())
		d.deferUIEffect(d.preview.setSelectionForSnapshot(id, d.selectedAssetIsVideo(), true, d.assetStatusVersion))
	}
	d.rebuildAssetOrder()
	d.cancelPaletteAssetSearchOnUI(true)
	d.bumpPaletteContextOnUI()
}
